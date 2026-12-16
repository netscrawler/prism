// Package smb сохраняет отчёты на SMB-ресурсе.
package smb

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"sync"

	"support_bot/internal/delivery/guard"
	"support_bot/internal/delivery/outcome"
	"support_bot/internal/models"
	"support_bot/internal/pkg/retry"

	"github.com/hirochachacha/go-smb2"
)

// share — смонтированная папка.
type share interface {
	// WriteFile записывает файл в смонтированную папку.
	WriteFile(
		ctx context.Context,
		name string,
		data []byte,
		perm os.FileMode,
	) error
	// Stat возвращает сведения о файле в смонтированной папке.
	Stat(name string) (os.FileInfo, error)
	// Umount размонтирует сетевую папку.
	Umount() error
}

type mountedShare struct{ *smb2.Share }

func (s mountedShare) WriteFile(
	ctx context.Context,
	name string,
	data []byte,
	perm os.FileMode,
) error {
	return s.WithContext(ctx).WriteFile(name, data, perm)
}

// SMB управляет подключением к сетевой папке и повторными попытками загрузки.
type SMB struct {
	// cfg содержит настройки сервиса.
	cfg Config
	// delays задаёт паузы между повторными попытками.
	delays retry.Delays

	mu sync.RWMutex // защищает conn, session, fs
	// conn содержит сетевое SMB-соединение.
	conn net.Conn
	// session содержит авторизованную SMB-сессию.
	session *smb2.Session
	// fs содержит смонтированную сетевую папку.
	fs share

	// cancel останавливает фоновый монитор подключения.
	cancel context.CancelFunc

	// log записывает события и ошибки доставки.
	log *slog.Logger
}

// New создаёт SMB-клиент и запускает монитор подключения.
func New(
	ctx context.Context,
	cfg Config,
	delays retry.Delays,
	log *slog.Logger,
) (*SMB, error) {
	l := log.With(slog.Any("module", "samba_sender"))
	r := &SMB{
		cfg:    cfg,
		delays: delays,
		log:    l,
	}

	if !cfg.Active {
		return r, nil
	}

	err := r.connect(ctx)
	if err != nil {
		l.ErrorContext(
			ctx,
			"Error while connect to share",
			slog.Any("error", err),
		)

		return nil, err
	}

	ctx, cancel := context.WithCancel(ctx)

	r.cancel = cancel
	r.startMonitor(ctx)

	return r, nil
}

// Close останавливает монитор подключения и освобождает сетевые ресурсы.
func (smb *SMB) Close() error {
	if !smb.cfg.Active {
		return nil
	}

	smb.log.Info("start closing connection")

	if smb.cancel != nil {
		smb.cancel()
	}

	smb.mu.Lock()
	defer smb.mu.Unlock()

	if smb.fs != nil {
		err := smb.fs.Umount()
		if err != nil {
			smb.log.Error("error unmount share", slog.Any("error", err))
		}
	}

	if smb.session != nil {
		err := smb.session.Logoff()
		if err != nil {
			smb.log.Error("error logoff session", slog.Any("error", err))
		}
	}

	if smb.conn != nil {
		err := smb.conn.Close()
		if err != nil {
			smb.log.Error("failed close connection", slog.Any("error", err))
		}

		return err
	}

	smb.log.Info("smb connection closed")

	return nil
}

// Upload загружает файл в удалённую папку с повтором временных ошибок.
func (smb *SMB) Upload(
	ctx context.Context,
	remote string,
	data models.Data,
) error {
	if !smb.cfg.Active {
		return errors.New("smb conn inactive from config")
	}

	if remote == "" || data.FileName == "" {
		return errors.New("empty SMB destination")
	}

	remotePath := filepath.Join(remote, data.FileName)
	raw := data.Data.Bytes()

	return retry.Do(
		ctx,
		smb.delays,
		smb.log,
		"smb.Upload",
		func(ctx context.Context) error {
			return smb.write(ctx, remotePath, data.Name(), raw)
		},
	)
}

// write записывает файл в открытую сетевую папку.
func (smb *SMB) write(
	ctx context.Context,
	remotePath, name string,
	raw []byte,
) error {
	smb.mu.RLock()
	defer smb.mu.RUnlock()

	if smb.fs == nil {
		return errors.New("smb not connected")
	}

	return guard.Attempt(ctx, true, func(ctx context.Context) error {
		if err := ctx.Err(); err != nil {
			return retry.Permanent(err)
		}

		err := smb.fs.WriteFile(ctx, remotePath, raw, 0o644)
		if err != nil {
			smb.log.ErrorContext(
				ctx,
				"failed write remote file",
				slog.Any("file", name),
				slog.Any("error", err),
			)

			return retry.Permanent(
				outcome.MarkUnknown(fmt.Errorf("write SMB file: %w", err)),
			)
		}

		return nil
	})
}
