package settingsapi

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/platform/reviewalert"
)

// reviewAlertRoute is one review queue's settings surface: the store holding
// its configuration and the target naming its defaults.
type reviewAlertRoute struct {
	store  reviewalert.SettingsStore
	target reviewalert.Target
}

// knowledgeRoute is the knowledge insight queue's settings surface (#803).
func (h *handler) knowledgeRoute() reviewAlertRoute {
	return reviewAlertRoute{store: h.cfg.ReviewAlert, target: reviewalert.KnowledgeTarget()}
}

// reviewAlertPath is where the review-queue alert settings routes live.
const reviewAlertPath = "/api/v1/admin/settings/review-queue-alert"

// registerReviewAlert mounts the knowledge review-queue alert settings
// routes. Like the SMTP routes, reads need only the store and writes need
// database config mode.
func registerReviewAlert(mux *http.ServeMux, h *handler) {
	registerAlertSettings(mux, h, reviewAlertPath, h.cfg.ReviewAlert != nil, alertHandlers{get: h.getReviewAlert, set: h.setReviewAlert})
}

// getReviewAlert handles GET /api/v1/admin/settings/review-queue-alert.
//
// @Summary      Get knowledge review-queue alert settings
// @Description  Returns the knowledge review-queue staleness alert configuration. Before an operator has written one, the platform defaults are returned with no recipients, and warnings state that nothing will be delivered.
// @Tags         Settings
// @Produce      json
// @Success      200  {object}  reviewalert.SettingsView
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/review-queue-alert [get]
func (h *handler) getReviewAlert(w http.ResponseWriter, r *http.Request) {
	writeReviewAlert(w, r, h.knowledgeRoute())
}

// setReviewAlert handles PUT /api/v1/admin/settings/review-queue-alert.
//
// @Summary      Update knowledge review-queue alert settings
// @Description  Upserts the knowledge review-queue staleness alert configuration: the pending-count and age thresholds, the re-alert cooldown, and the recipients the digest is delivered to.
// @Tags         Settings
// @Accept       json
// @Produce      json
// @Param        request  body  reviewalert.SettingsInput  true  "Review-queue alert settings"
// @Success      200  {object}  reviewalert.SettingsView
// @Failure      400  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/review-queue-alert [put]
func (h *handler) setReviewAlert(w http.ResponseWriter, r *http.Request) {
	h.storeReviewAlert(w, r, h.knowledgeRoute())
}

// writeReviewAlert answers with one queue's stored configuration, or the
// platform defaults when an operator has never written one.
func writeReviewAlert(w http.ResponseWriter, r *http.Request, route reviewAlertRoute) {
	settings, err := reviewalert.SettingsOf(r.Context(), route.store, route.target)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "reading review queue alert settings failed")
		return
	}
	writeJSON(w, http.StatusOK, settings.View())
}

// storeReviewAlert upserts one queue's configuration and answers with the
// stored result, so the caller sees normalized recipients and re-evaluated
// warnings rather than an echo of what it sent.
func (h *handler) storeReviewAlert(w http.ResponseWriter, r *http.Request, route reviewAlertRoute) {
	var req reviewalert.SettingsInput
	if err := h.cfg.Decode(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if errMsg := req.Validate(); errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}
	stored, err := reviewalert.SettingsOf(r.Context(), route.store, route.target)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "reading review queue alert settings failed")
		return
	}
	next, err := req.Settings(route.target, stored)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !h.routingValid(w, r, next.Recipients) {
		return
	}
	if err := route.store.Set(r.Context(), next, h.cfg.Author(r)); err != nil {
		writeError(w, http.StatusInternalServerError, "storing review queue alert settings failed")
		return
	}
	writeReviewAlert(w, r, route)
}

// approvalAlertPath is where the approvals queue alert settings routes live.
const approvalAlertPath = "/api/v1/admin/settings/approval-queue-alert"

// approvalsRoute is the approvals queue's settings surface (#2437).
func (h *handler) approvalsRoute() reviewAlertRoute {
	return reviewAlertRoute{store: h.cfg.ApprovalAlert, target: reviewalert.ApprovalsTarget()}
}

// registerApprovalAlert mounts the approvals queue alert settings routes.
func registerApprovalAlert(mux *http.ServeMux, h *handler) {
	registerAlertSettings(mux, h, approvalAlertPath, h.cfg.ApprovalAlert != nil, alertHandlers{get: h.getApprovalAlert, set: h.setApprovalAlert})
}

// getApprovalAlert handles GET /api/v1/admin/settings/approval-queue-alert.
//
// @Summary      Get approvals queue alert settings
// @Description  Returns the approvals queue staleness alert configuration (#2437): held calls and handler versions waiting for a decision, and when the person a request waits on is reminded (remind_person_days) and the others see it too (show_others_days) (#3710): 2 and 5 days until an operator sets them, 0 for never. Before an operator has written one, the platform defaults are returned with no recipients, and warnings state that nothing will be delivered.
// @Tags         Settings
// @Produce      json
// @Success      200  {object}  reviewalert.SettingsView
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/approval-queue-alert [get]
func (h *handler) getApprovalAlert(w http.ResponseWriter, r *http.Request) {
	writeReviewAlert(w, r, h.approvalsRoute())
}

// setApprovalAlert handles PUT /api/v1/admin/settings/approval-queue-alert.
//
// @Summary      Update approvals queue alert settings
// @Description  Upserts the approvals queue staleness alert configuration: the pending-count and age thresholds, the re-alert cooldown, the recipients and channels the alert is delivered to, and for requests that wait on a person after how many days they are reminded once (remind_person_days) and the request is among the administrator requests as well (show_others_days), each 0 to 365 with 0 for never (#3710). A period left out keeps its value. Nobody is reminded while enabled is false.
// @Tags         Settings
// @Accept       json
// @Produce      json
// @Param        request  body  reviewalert.SettingsInput  true  "Approvals queue alert settings"
// @Success      200  {object}  reviewalert.SettingsView
// @Failure      400  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/approval-queue-alert [put]
func (h *handler) setApprovalAlert(w http.ResponseWriter, r *http.Request) {
	h.storeReviewAlert(w, r, h.approvalsRoute())
}
