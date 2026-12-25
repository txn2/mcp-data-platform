package runagain

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/google/uuid"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
)

const (
	usedRuns   = 100
	usedValues = 10
)

// Used is the values the caller gave an automation before, newest first, by
// the name of the question.
type Used struct {
	Values map[string][]any `json:"values"`
}

// used answers the values the caller used before.
//
// @Summary      Read the values you used before
// @Description  For each question of the run form, the last 10 different values the caller gave this automation in their own last 100 runs, newest first. The runs of other people are not in it, nor is a value that holds a secret.
// @Tags         Scripts
// @Produce      json
// @Param        id  path  string  true  "Script ID"
// @Success      200  {object}  Used
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/used-values [get]
func (a *api) used(w http.ResponseWriter, r *http.Request) {
	who, id := a.Who(r), r.PathValue("id")
	if who == "" {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	if uuid.Validate(id) != nil {
		httpjson.WriteJSON(w, http.StatusOK, Used{Values: map[string][]any{}})
		return
	}
	out, err := a.usedBy(r.Context(), who, id)
	if err != nil {
		a.fail(w, r, fmt.Errorf("reading the values used before: %w", err))
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// usedBy reads the values who gave the automation.
func (a *api) usedBy(ctx context.Context, who, id string) (*Used, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT params FROM (
		SELECT params, created_at FROM script_runs WHERE script_id = $1::uuid AND lower(requested_by) = lower($2) ORDER BY created_at DESC LIMIT $3) t
		ORDER BY created_at DESC`, id, who, usedRuns)
	if err != nil {
		return nil, fmt.Errorf("listing the runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out, seen := &Used{Values: map[string][]any{}}, map[string]bool{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("a run: %w", err)
		}
		params := map[string]any{}
		if json.Unmarshal(raw, &params) == nil {
			out.add(params, seen)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing the runs: %w", err)
	}
	return out, nil
}

// add keeps the values of one run that are not in seen and hold no secret.
func (u *Used) add(params map[string]any, seen map[string]bool) {
	for name, value := range params {
		key := name + "\x00" + asText(value)
		if value == nil || value == "" || seen[key] || len(u.Values[name]) == usedValues || Secret(name, value) {
			continue
		}
		seen[key] = true
		u.Values[name] = append(u.Values[name], value)
	}
}
