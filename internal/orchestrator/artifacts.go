package orchestrator

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"slices"
	"strings"
	"time"

	"prism/internal/artifact"
	"prism/internal/export/layout"
	"prism/internal/generator"
	"prism/internal/models"
	"prism/internal/params"
	"prism/internal/pipeline"

	"github.com/google/uuid"
)

var errResultTooLarge = errors.New("run result too large")

const (
	artifactPersistenceTimeout = 5 * time.Second
)

func exceedsResultLimit(result generator.Result, remaining int64) bool {
	if remaining <= 0 {
		return false
	}

	// Pipeline retains complete outputs even when cancellation interrupts later outputs.
	if result.Pipeline != nil {
		return remainingBytes(result.Pipeline.Artifacts, remaining) < 0
	}

	for _, file := range result.Files {
		if int64(file.Data.Len()) > remaining {
			return true
		}

		remaining -= int64(file.Data.Len())
	}

	return false
}

func remainingBytes(files []pipeline.Artifact, remaining int64) int64 {
	if remaining <= 0 {
		remaining = math.MaxInt64
	}

	for _, file := range files {
		if int64(len(file.Bytes)) > remaining {
			return -1
		}

		remaining -= int64(len(file.Bytes))
	}

	return remaining
}

func isRunLimit(err error) bool {
	return errors.Is(err, errResultTooLarge) ||
		errors.Is(err, pipeline.ErrWorkspaceLimit) ||
		errors.Is(err, artifact.ErrStorageFull)
}

func failArtifactPublication(run *models.Run, err error) {
	run.Status, run.DataHash = models.RunStatusFailed, ""
	run.ErrorCode, run.Error = reportRunError(err)
}

// Один выход может сформировать несколько файлов. Сохраняем его исходные
// таблицы только в пакете хранилища, отдельно от файлов доставки.
func storageBatch(
	ctx context.Context,
	graph *pipeline.Result,
	maxBytes int64,
) ([]pipeline.Artifact, error) {
	remaining := remainingBytes(graph.Artifacts, maxBytes)
	if remaining < 0 {
		return nil, errResultTooLarge
	}

	files := slices.Clip(graph.Artifacts)
	seen := make(map[string]bool)

	for _, file := range graph.Artifacts {
		node := graph.Nodes[file.NodeID]
		if node == nil || seen[file.NodeID] {
			continue
		}

		seen[file.NodeID] = true
		for name, data := range node.Inputs {
			if strings.EqualFold(name, "_meta") || params.IsSQLTableName(name) {
				continue
			}

			item, err := artifact.NewTable(
				ctx,
				file.NodeID,
				name,
				data,
				remaining,
			)
			if errors.Is(err, io.ErrShortBuffer) {
				return nil, errResultTooLarge
			}

			if err != nil {
				return nil, err
			}

			remaining -= int64(len(item.Bytes))

			files = append(files, item)
		}
	}

	return files, nil
}

func (o *Orchestrator) publishArtifacts(
	ctx context.Context,
	runID uuid.UUID,
	result generator.Result,
) error {
	if o.artifacts == nil || runID == uuid.Nil || result.Pipeline == nil ||
		len(result.Pipeline.Artifacts) == 0 {
		return nil
	}

	err := o.storeArtifacts(ctx, runID, result.Pipeline)
	if ctx.Err() == nil || !errors.Is(err, ctx.Err()) ||
		errors.Is(err, artifact.ErrPublicationUnknown) {
		return err
	}

	// Retry only a known rollback. An ambiguous commit may already have published the batch.
	persist, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		artifactPersistenceTimeout,
	)
	defer cancel()

	return o.storeArtifacts(persist, runID, result.Pipeline)
}

func (o *Orchestrator) storeArtifacts(
	ctx context.Context,
	runID uuid.UUID,
	graph *pipeline.Result,
) error {
	files, err := storageBatch(ctx, graph, o.maxResultBytes)
	if err != nil {
		return err
	}

	return o.artifacts.Publish(
		ctx,
		runID,
		files,
		time.Now().Add(o.artifactRetention),
	)
}

func (o *Orchestrator) retainStopped(
	ctx context.Context,
	report models.Report,
	result generator.Result,
	run *models.Run,
	generateErr error,
) {
	if o.artifacts == nil || run.ID == uuid.Nil || isRunLimit(generateErr) ||
		result.Pipeline == nil ||
		len(result.Pipeline.Artifacts) == 0 {
		return
	}

	persist, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		artifactPersistenceTimeout,
	)
	defer cancel()

	duplicate, err := o.isDuplicate(persist, report, result, run)

	run.DataHash = ""

	if err != nil || duplicate {
		return
	}

	err = o.storeArtifacts(persist, run.ID, result.Pipeline)
	if err != nil {
		o.log.WarnContext(ctx, "persist interrupted run artifacts failed")
	}
}

// publicArchive объединяет таблицы CSV или страницы PNG одного выхода в порядке экспорта.
func (o *Orchestrator) publicArchive(
	ctx context.Context,
	report string,
	files []models.Data,
) (models.Data, error) {
	var data bytes.Buffer

	archive := zip.NewWriter(&data)

	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return models.Data{}, err
		}

		// Экспорт уже присвоил уникальные имена без каталогов.
		entry, err := archive.CreateHeader(
			&zip.FileHeader{Name: file.FileName, Method: zip.Store},
		)
		if err != nil {
			return models.Data{}, err
		}

		if _, err := entry.Write(file.Data.Bytes()); err != nil {
			return models.Data{}, err
		}
	}

	if err := archive.Close(); err != nil {
		return models.Data{}, err
	}

	if o.maxResultBytes > 0 && int64(data.Len()) > o.maxResultBytes {
		return models.Data{}, errResultTooLarge
	}

	format := files[0].Format
	base := layout.CleanFileName(report, "report")
	name := base + "_" + string(format) + ".zip"

	return models.NewArtifactData(format, name, data.Bytes()), nil
}
