package homelayout

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

const (
	path = "/api/v1/portal/me/home"

	maxWidgets = 24
	maxBody    = 16 << 10

	changedElsewhere = "Home was changed in another window. Load it again to see the change."
)

// Arrangement is a person's Home.
type Arrangement struct {
	// Version names this arrangement: a save says which one it is based on. It
	// is 0 while the person has none of their own.
	Version int64 `json:"version" example:"42"`
	// Widgets are in reading order. There are none at version 0, where the
	// portal shows the default, and none in a Home whose widgets were all removed.
	Widgets []Widget `json:"widgets"`
}

type api struct {
	db  *sql.DB
	who func(*http.Request) string
}

// Mount serves a person's arrangement behind wrap. who names the caller, empty
// when nobody is signed in.
func Mount(mux *http.ServeMux, db *sql.DB, wrap func(http.Handler) http.Handler, who func(*http.Request) string) {
	a := &api{db: db, who: who}
	mux.Handle("GET "+path, wrap(a.signedIn(a.get)))
	mux.Handle("PUT "+path, wrap(a.signedIn(a.save)))
	mux.Handle("DELETE "+path, wrap(a.signedIn(a.reset)))
}

func (a *api) signedIn(next func(http.ResponseWriter, *http.Request, string)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who := strings.ToLower(a.who(r))
		if who == "" {
			httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		next(w, r, who)
	})
}

// get handles GET /api/v1/portal/me/home.
//
// @Summary      Read how you arranged Home
// @Description  The widgets of the caller's Home in reading order, with the settings that differ from the default. A person who changed nothing has version 0 and no widgets, and gets the default of the installed release. A widget or a setting this release does not know is left out.
// @Tags         User
// @Produce      json
// @Success      200  {object}  Arrangement
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/me/home [get]
func (a *api) get(w http.ResponseWriter, r *http.Request, who string) {
	out, err := a.read(r.Context(), who)
	if err != nil {
		failed(w, r, "reading", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (a *api) read(ctx context.Context, who string) (Arrangement, error) {
	var out Arrangement
	var raw []byte
	err := a.db.QueryRowContext(ctx, `SELECT version, widgets FROM home_arrangements WHERE owner = $1`, who).Scan(&out.Version, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, fmt.Errorf("reading an arrangement of Home: %w", err)
	}
	// One by one: what a newer release stored in a form of its own is left out,
	// and the rest stays.
	var stored []json.RawMessage
	if err := json.Unmarshal(raw, &stored); err != nil {
		return out, fmt.Errorf("reading an arrangement of Home: %w", err)
	}
	out.Widgets = []Widget{}
	for _, one := range stored {
		var widget Widget
		if json.Unmarshal(one, &widget) == nil && widget.keep() {
			out.Widgets = append(out.Widgets, widget)
		}
	}
	return out, nil
}

// save handles PUT /api/v1/portal/me/home.
//
// @Summary      Save how you arranged Home
// @Description  Replaces the caller's arrangement with at most 24 widgets. version is the one it is based on, 0 for a person who has none; when Home was changed since then, nothing is saved and the answer is 409. A widget, a setting or a value the portal does not have is refused, and a setting that equals its default is not kept.
// @Tags         User
// @Accept       json
// @Produce      json
// @Param        body  body  Arrangement  true  "The widgets in reading order, and the version they are based on"
// @Success      200  {object}  Arrangement
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/me/home [put]
func (a *api) save(w http.ResponseWriter, r *http.Request, who string) {
	var in Arrangement
	if httpjson.DecodeBody(w, r, &in, maxBody) != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "an arrangement is an object with version and widgets, of at most 16 KB")
		return
	}
	if err := in.check(); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	err := a.write(r.Context(), who, &in)
	if errors.Is(err, sql.ErrNoRows) {
		httpjson.WriteError(w, http.StatusConflict, changedElsewhere)
		return
	}
	if err != nil {
		failed(w, r, "saving", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, in)
}

// write stores an arrangement over the version it is based on, and gives it its
// new one. It is sql.ErrNoRows when that is no longer the stored one.
func (a *api) write(ctx context.Context, who string, in *Arrangement) error {
	widgets, err := json.Marshal(in.Widgets)
	if err != nil {
		return fmt.Errorf("encoding an arrangement of Home: %w", err)
	}
	query, args := `UPDATE home_arrangements
		SET widgets = $2, version = nextval('home_arrangements_version'), updated_at = NOW()
		WHERE owner = $1 AND version = $3 RETURNING version`, []any{who, widgets, in.Version}
	if in.Version == 0 {
		query, args = `INSERT INTO home_arrangements (owner, widgets) VALUES ($1, $2)
			ON CONFLICT (owner) DO NOTHING RETURNING version`, args[:2]
	}
	if err := a.db.QueryRowContext(ctx, query, args...).Scan(&in.Version); err != nil {
		return fmt.Errorf("saving an arrangement of Home: %w", err)
	}
	return nil
}

func (in *Arrangement) check() error {
	if in.Widgets == nil {
		return errors.New("widgets is a list; delete the arrangement to go back to the default")
	}
	if len(in.Widgets) > maxWidgets {
		return fmt.Errorf("home has at most %d widgets", maxWidgets)
	}
	for i := range in.Widgets {
		if err := in.Widgets[i].check(); err != nil {
			return err
		}
	}
	return nil
}

// reset handles DELETE /api/v1/portal/me/home.
//
// @Summary      Go back to the default Home
// @Description  Deletes the caller's arrangement. version is the one the caller saw; when Home was changed since then, nothing is deleted and the answer is 409. Without an arrangement there is nothing to do.
// @Tags         User
// @Produce      json
// @Param        version  query  int  true  "The version the caller saw"
// @Success      200  {object}  Arrangement
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/me/home [delete]
func (a *api) reset(w http.ResponseWriter, r *http.Request, who string) {
	version, err := strconv.Atoi(r.URL.Query().Get("version"))
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "version is the version of the arrangement you saw")
		return
	}
	// One statement: whether a row is left that is not the one the caller saw.
	var newer bool
	err = a.db.QueryRowContext(r.Context(), `WITH gone AS (DELETE FROM home_arrangements WHERE owner = $1 AND version = $2 RETURNING owner)
		SELECT EXISTS (SELECT 1 FROM home_arrangements WHERE owner = $1) AND NOT EXISTS (SELECT 1 FROM gone)`, who, version).Scan(&newer)
	if err != nil {
		failed(w, r, "resetting", err)
		return
	}
	if newer {
		httpjson.WriteError(w, http.StatusConflict, changedElsewhere)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, Arrangement{})
}

func failed(w http.ResponseWriter, r *http.Request, doing string, err error) {
	reqlog.Failed(r, "home: "+doing+" failed", err)
	httpjson.WriteError(w, http.StatusInternalServerError, doing+" your Home failed; nothing was changed")
}
