package common

import (
	"net/http"

	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
)

// Имена параметров пути HTTP-маршрутов.
const (
	PathArtifactID   = "artifact_id"
	PathConnectionID = "connection_id"
	PathDatasetID    = "dataset_id"
	PathGroupID      = "group_id"
	PathID           = "id"
	PathName         = "name"
	PathNodeID       = "node_id"
	PathResultID     = "result_id"
	PathRunID        = "run_id"
	PathSessionID    = "session_id"
	PathToken        = "token"
	PathTokenID      = "token_id"
	PathUserID       = "user_id"
	PathVersion      = "version"
)

// PathUUID читает UUID из параметра пути и отвечает 404 при неверном значении.
func PathUUID(
	w http.ResponseWriter,
	r *http.Request,
	name string,
) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		httplib.ErrNotFound.WriteCtx(w, r)

		return uuid.Nil, false
	}

	return id, true
}
