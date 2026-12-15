package cli

import (
	"os/user"

	"support_bot/internal/audit"

	"github.com/google/uuid"
)

func ctlActor() audit.Actor {
	login := string(audit.MethodCtl)
	if current, err := user.Current(); err == nil {
		login = current.Username
	}

	return audit.Actor{
		Login:  "system:" + login,
		Method: audit.MethodCtl,
		OpID:   uuid.NewString(),
	}
}
