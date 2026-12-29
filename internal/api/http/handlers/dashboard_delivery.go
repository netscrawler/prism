package handlers

import (
	"net/http"

	"prism/internal/api/http/common"
	"prism/internal/pkg/httplib"
	"prism/internal/service"
)

// Delivery управляет личной доставкой снимка дашборда.
func (h *DashboardsHandler) Delivery(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	ctx := r.Context()

	var err error

	switch r.Method {
	case http.MethodGet:
		var setting *service.DashboardDelivery

		setting, err = h.manager.GetDelivery(ctx, id)
		if err == nil {
			respondJSON(
				w,
				r,
				h.log,
				http.StatusOK,
				setting,
				"write dashboard delivery",
			)

			return
		}

	case http.MethodPut:
		input, ok := ctx.Value(dashboardDeliveryKey{}).(*service.DashboardDelivery)
		if !ok {
			httplib.ErrInternal.WriteCtx(w, r)

			return
		}

		err = h.manager.SetDelivery(ctx, id, *input)

	case http.MethodDelete:
		err = h.manager.DeleteDelivery(ctx, id)
	}

	if err != nil {
		h.fail(w, r, id, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}
