// Package siteshots takes pictures of a site's pages as jobs and keeps them for
// the person who took them, for 7 days (#3385).
package siteshots

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitecapture"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

const (
	// KeptDays is how long a picture is kept, and maxKept how many of one
	// person's a site keeps: the newest.
	KeptDays = 7
	maxKept  = 100
	// undoFor is how long a deleted picture can be brought back.
	undoFor = time.Hour
	// maxAddress bounds the address a job is listed with.
	maxAddress = 200
)

// Capturer draws a page: sitecapture.Service.
type Capturer interface {
	Capture(ctx context.Context, actor sitesvc.Actor, req sitecapture.Request) (*sitecapture.Result, error)
}

// Service takes and keeps pictures.
type Service struct {
	Sites   *sitesvc.Service
	Capture Capturer
	DB      *sql.DB
}

// Picture is one picture of a capture.
type Picture struct {
	Size string `json:"size" example:"phone"`
	// Y is how far down the page the picture starts, and Shows the part of the
	// page it is of, in the page's CSS pixels.
	Y           int            `json:"y" example:"0"`
	Shows       *headless.Rect `json:"shows,omitempty"`
	Width       int            `json:"width" example:"390"`
	Height      int            `json:"height" example:"844"`
	ContentType string         `json:"content_type" example:"image/png"`
	Bytes       int            `json:"bytes" example:"81200"`
}

// Asked is how the picture was asked for. What a step typed is not kept.
type Asked struct {
	Path     string   `json:"path" example:"/opening-hours"`
	Size     string   `json:"size,omitempty" example:"phone"`
	Sizes    []string `json:"sizes,omitempty"`
	FullPage bool     `json:"full_page,omitempty"`
	sitecapture.Look
}

// Shot is a picture somebody took, and what was found on the page.
type Shot struct {
	ID          string    `json:"id" example:"shot_7d1f"`
	Environment string    `json:"environment" example:"dev"`
	Release     int       `json:"release" example:"19"`
	Path        string    `json:"path" example:"/opening-hours"`
	CreatedAt   time.Time `json:"created_at"`
	// Until is when it is deleted.
	Until    time.Time `json:"until"`
	Asked    Asked     `json:"asked"`
	Pictures []Picture `json:"pictures"`
	// Found is what was found on the page, on one picture only.
	Found *sitecapture.Result `json:"found,omitempty"`
}

// Taken is what the job of a picture answers.
type Taken struct {
	Shot string `json:"shot" example:"shot_7d1f"`
}

// Start takes a picture as a job of the person's own, whose result is a Taken.
func (s *Service) Start(ctx context.Context, actor sitesvc.Actor, st *site.Site, req sitecapture.Request) (*site.Job, error) {
	if s.Sites.Objects == nil {
		return nil, &sitesvc.RefusedError{Msg: "Pages cannot be captured: this deployment stores no files."}
	}
	stages := stagesOf(req)
	source := strings.ToValidUTF8(req.Path[:min(len(req.Path), maxAddress)], "")
	return siteenv.New(s.Sites).StartOwn(ctx, actor, st.ID, siteenv.OwnJob{
		Kind: site.JobCapture, Environment: req.Environment, Source: source, Phase: stages[0].name, Done: 1, Total: len(stages),
		Work: func(ctx context.Context, tell func(string, int, int)) (any, error) {
			req.Site, req.Places = st.ID, true
			req.Stage = func(stage string) {
				for i, one := range stages {
					if one.is == stage {
						tell(one.name, i+1, len(stages))
					}
				}
			}
			got, err := s.Capture.Capture(ctx, actor, req)
			if err != nil {
				return nil, err
			}
			id, err := s.keep(ctx, actor, st, req, got)
			if err != nil {
				return nil, err
			}
			return Taken{Shot: id}, nil
		},
	})
}

type stage struct{ is, name string }

// stagesOf are the steps of a capture as they are shown.
func stagesOf(req sitecapture.Request) []stage {
	out := []stage{{"", "Opening the page"}}
	switch n := len(req.Look.Steps); n {
	case 0:
	case 1:
		out = append(out, stage{headless.StageSteps, "Doing 1 step"})
	default:
		out = append(out, stage{headless.StageSteps, fmt.Sprintf("Doing %d steps", n)})
	}
	name := "Taking the picture"
	if n := len(req.Sizes); n > 1 {
		name = fmt.Sprintf("Taking %d pictures", n)
	}
	out = append(out, stage{headless.StagePicture, name})
	if req.Look.Accessibility {
		out = append(out, stage{headless.StageAccessibility, "Looking for accessibility problems"})
	}
	return out
}

func key(siteID, id string, n int) string {
	return fmt.Sprintf("sites/%s/captures/%s/%d", siteID, id, n)
}

func (s *Service) keep(ctx context.Context, actor sitesvc.Actor, st *site.Site, req sitecapture.Request, got *sitecapture.Result) (string, error) {
	id := "shot_" + uuid.NewString()
	shot := Shot{Release: got.Release, Path: got.Path, Asked: Asked{Path: got.Path, Size: req.Size, Sizes: req.Sizes, FullPage: req.FullPage, Look: req.Look}, Found: got}
	all := got.Pictures
	if len(all) == 0 {
		all = []sitecapture.Picture{{Size: got.Size, Shows: got.Shows, Width: got.Width, Height: got.Height, Image: got.Image, ContentType: got.ContentType}}
	}
	for i, p := range all {
		if err := s.Sites.Objects.PutObject(ctx, s.Sites.Bucket, key(st.ID, id, i), p.Image, p.ContentType); err != nil {
			s.drop(ctx, st.ID, id, i)
			return "", fmt.Errorf("storing a picture: %w", err)
		}
		shot.Pictures = append(shot.Pictures, Picture{Size: p.Size, Y: p.Y, Shows: p.Shows, Width: p.Width, Height: p.Height, ContentType: p.ContentType, Bytes: len(p.Image)})
	}
	if err := s.record(ctx, row{id: id, siteID: st.ID, env: got.Environment, person: actor.Email}, shot); err != nil {
		s.drop(ctx, st.ID, id, len(all))
		return "", err
	}
	return id, nil
}

// row is where a picture is recorded: its id, whose it is and what it is of.
type row struct{ id, siteID, env, person string }

func (s *Service) record(ctx context.Context, at row, shot Shot) error {
	report, err := json.Marshal(shot)
	if err != nil {
		return fmt.Errorf("recording a picture: %w", err)
	}
	pictures, err := json.Marshal(shot.Pictures)
	if err != nil {
		return fmt.Errorf("recording a picture: %w", err)
	}
	if _, err := s.DB.ExecContext(ctx, `
		WITH kept AS (INSERT INTO site_captures (id, site_id, environment, created_by, page, report, pictures) VALUES ($1, $2, $3, $4, $5, $6, $7))
		UPDATE site_captures SET deleted_at = NOW() - INTERVAL '1 day' WHERE deleted_at IS NULL AND id IN (
			SELECT id FROM site_captures WHERE site_id = $2 AND created_by = $4 AND deleted_at IS NULL ORDER BY created_at DESC OFFSET $8)`,
		at.id, at.siteID, at.env, at.person, shot.Path, report, pictures, maxKept-1); err != nil {
		return fmt.Errorf("recording a picture: %w", err)
	}
	return nil
}

// drop deletes the first n pictures of a capture.
func (s *Service) drop(ctx context.Context, siteID, id string, n int) bool {
	ok := true
	for i := range n {
		if err := s.Sites.Objects.DeleteObject(context.WithoutCancel(ctx), s.Sites.Bucket, key(siteID, id, i)); err != nil {
			ok = false
			slog.WarnContext(ctx, "sites: deleting a picture failed", "error", logsan.SanitizeForLog(err.Error()))
		}
	}
	return ok
}

// errNone is a picture there is none of, for the person asking.
var errNone = &NotFoundError{}

// NotFoundError is a picture that is not there.
type NotFoundError struct{}

func (*NotFoundError) Error() string {
	return "There is no such picture. A picture is deleted after 7 days."
}

const mine = `site_id = $1 AND created_by = $2 AND environment = ANY($3) AND created_at > NOW() - make_interval(days => $4)`

// List are the pictures a person took of the environments they can open, the
// newest first, without what was found.
func (s *Service) List(ctx context.Context, siteID, person string, open []string) ([]Shot, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, environment, created_at, report - 'found' FROM site_captures WHERE `+mine+` AND deleted_at IS NULL ORDER BY created_at DESC, id LIMIT $5`,
		siteID, person, pq.Array(open), KeptDays, maxKept)
	if err != nil {
		return nil, fmt.Errorf("listing pictures: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Shot{}
	for rows.Next() {
		one, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *one)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing pictures: %w", err)
	}
	return out, nil
}

func scan(row interface{ Scan(...any) error }) (*Shot, error) {
	var id, env string
	var at time.Time
	var report []byte
	err := row.Scan(&id, &env, &at, &report)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNone
	}
	if err != nil {
		return nil, fmt.Errorf("reading a picture: %w", err)
	}
	out := &Shot{}
	if err := json.Unmarshal(report, out); err != nil {
		return nil, fmt.Errorf("reading a picture: %w", err)
	}
	out.ID, out.Environment, out.CreatedAt, out.Until = id, env, at, at.AddDate(0, 0, KeptDays)
	return out, nil
}

// One is a picture with what was found on its page.
func (s *Service) One(ctx context.Context, siteID, person string, open []string, id string) (*Shot, error) {
	return scan(s.DB.QueryRowContext(ctx, `
		SELECT id, environment, created_at, report FROM site_captures WHERE `+mine+` AND deleted_at IS NULL AND id = $5`,
		siteID, person, pq.Array(open), KeptDays, id))
}

// Image is picture n of a capture, from 0.
func (s *Service) Image(ctx context.Context, siteID string, shot *Shot, n int) ([]byte, error) {
	if n < 0 || n >= len(shot.Pictures) {
		return nil, errNone
	}
	body, _, err := s.Sites.Objects.GetObject(ctx, s.Sites.Bucket, key(siteID, shot.ID, n))
	if err != nil {
		return nil, fmt.Errorf("reading a picture: %w", err)
	}
	return body, nil
}

// Delete deletes a picture.
func (s *Service) Delete(ctx context.Context, siteID, person string, open []string, id string) error {
	return s.mark(ctx, `UPDATE site_captures SET deleted_at = NOW() WHERE `+mine+` AND deleted_at IS NULL AND id = $5`,
		siteID, person, pq.Array(open), KeptDays, id)
}

// Restore brings back a picture deleted within the last hour.
func (s *Service) Restore(ctx context.Context, siteID, person string, open []string, id string) error {
	return s.mark(ctx, `UPDATE site_captures SET deleted_at = NULL WHERE `+mine+` AND deleted_at > NOW() - make_interval(secs => $6) AND id = $5`,
		siteID, person, pq.Array(open), KeptDays, id, undoFor.Seconds())
}

// mark runs a statement that deletes one picture or brings it back.
func (s *Service) mark(ctx context.Context, query string, args ...any) error {
	res, err := s.DB.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("deleting a picture: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errNone
	}
	return nil
}

// Expire deletes the pictures that are past their days, or were deleted and
// can no longer be brought back. A row goes after its pictures.
func (s *Service) Expire(ctx context.Context) error {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, site_id, jsonb_array_length(pictures) FROM site_captures
		 WHERE created_at <= NOW() - make_interval(days => $1) OR deleted_at <= NOW() - make_interval(secs => $2)`, KeptDays, undoFor.Seconds())
	if err != nil {
		return fmt.Errorf("listing expired pictures: %w", err)
	}
	defer func() { _ = rows.Close() }()
	type gone struct {
		id, site string
		n        int
	}
	var all []gone
	for rows.Next() {
		var g gone
		if err := rows.Scan(&g.id, &g.site, &g.n); err != nil {
			return fmt.Errorf("listing expired pictures: %w", err)
		}
		all = append(all, g)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("listing expired pictures: %w", err)
	}
	ids := []string{}
	for _, g := range all {
		if s.drop(ctx, g.site, g.id, g.n) {
			ids = append(ids, g.id)
		}
	}
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM site_captures WHERE id = ANY($1)`, pq.Array(ids)); err != nil {
		return fmt.Errorf("deleting expired pictures: %w", err)
	}
	return nil
}
