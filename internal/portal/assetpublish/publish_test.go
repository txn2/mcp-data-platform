package assetpublish

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/assetstatus"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

func newMock(t *testing.T) (*Postgres, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return New(db), mock
}

// expectLock expects the lock of an asset whose newest version is 5.
func expectLock(mock sqlmock.Sqlmock, published int) {
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(lockAssetSQL)).WithArgs("a1").
		WillReturnRows(sqlmock.NewRows([]string{"current_version", "published_version"}).AddRow(5, published))
}

const insertEvent = "INSERT INTO portal_asset_mark_events"

func TestPublish_AnOlderStoredVersionIsPublishedAndRecorded(t *testing.T) {
	p, mock := newMock(t)
	expectLock(mock, 0)
	mock.ExpectQuery(regexp.QuoteMeta(versionStoredSQL)).WithArgs("a1", 3).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectExec(regexp.QuoteMeta(setPublishedSQL)).WithArgs("a1", 3).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(insertEvent).WithArgs("a1", KindPublished, "", "3", "", "owner@example.com", false).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	got, err := p.Publish(context.Background(), "a1", 3, "owner@example.com")
	require.NoError(t, err)
	assert.Equal(t, 3, got)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPublish_ZeroPublishesTheNewestWithoutAVersionLookup(t *testing.T) {
	p, mock := newMock(t)
	expectLock(mock, 3)
	mock.ExpectExec(regexp.QuoteMeta(setPublishedSQL)).WithArgs("a1", 5).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(insertEvent).WithArgs("a1", KindPublished, "3", "5", "", "ed@example.com", false).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	got, err := p.Publish(context.Background(), "a1", 0, "ed@example.com")
	require.NoError(t, err)
	assert.Equal(t, 5, got)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPublish_TheVersionAlreadyPublishedWritesNothing(t *testing.T) {
	p, mock := newMock(t)
	expectLock(mock, 5)
	mock.ExpectCommit()

	got, err := p.Publish(context.Background(), "a1", 5, "owner@example.com")
	require.NoError(t, err)
	assert.Equal(t, 5, got)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPublish_Refusals(t *testing.T) {
	t.Run("after the newest", func(t *testing.T) {
		p, mock := newMock(t)
		expectLock(mock, 0)
		mock.ExpectRollback()
		_, err := p.Publish(context.Background(), "a1", 6, "x")
		require.ErrorIs(t, err, ErrInvalid)
		assert.Contains(t, err.Error(), "between 1 and the newest, 5")
	})
	t.Run("pruned", func(t *testing.T) {
		p, mock := newMock(t)
		expectLock(mock, 0)
		mock.ExpectQuery(regexp.QuoteMeta(versionStoredSQL)).WithArgs("a1", 2).
			WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
		mock.ExpectRollback()
		_, err := p.Publish(context.Background(), "a1", 2, "x")
		require.ErrorIs(t, err, ErrInvalid)
		assert.Contains(t, err.Error(), "no longer stored")
	})
	t.Run("missing or deleted asset", func(t *testing.T) {
		p, mock := newMock(t)
		mock.ExpectBegin()
		mock.ExpectQuery(regexp.QuoteMeta(lockAssetSQL)).WithArgs("a1").WillReturnError(sql.ErrNoRows)
		mock.ExpectRollback()
		_, err := p.Publish(context.Background(), "a1", 1, "x")
		require.ErrorIs(t, err, ErrNotFound)
	})
	t.Run("read failure", func(t *testing.T) {
		p, mock := newMock(t)
		mock.ExpectBegin()
		mock.ExpectQuery(regexp.QuoteMeta(lockAssetSQL)).WithArgs("a1").WillReturnError(errors.New("boom"))
		mock.ExpectRollback()
		_, err := p.Publish(context.Background(), "a1", 1, "x")
		require.ErrorContains(t, err, "reading the asset")
	})
	t.Run("version lookup failure", func(t *testing.T) {
		p, mock := newMock(t)
		expectLock(mock, 0)
		mock.ExpectQuery(regexp.QuoteMeta(versionStoredSQL)).WillReturnError(errors.New("boom"))
		mock.ExpectRollback()
		_, err := p.Publish(context.Background(), "a1", 2, "x")
		require.ErrorContains(t, err, "reading version 2")
	})
	t.Run("update failure", func(t *testing.T) {
		p, mock := newMock(t)
		expectLock(mock, 0)
		mock.ExpectExec(regexp.QuoteMeta(setPublishedSQL)).WillReturnError(errors.New("boom"))
		mock.ExpectRollback()
		_, err := p.Publish(context.Background(), "a1", 5, "x")
		require.ErrorContains(t, err, "publishing version 5")
	})
	t.Run("begin failure", func(t *testing.T) {
		p, mock := newMock(t)
		mock.ExpectBegin().WillReturnError(errors.New("boom"))
		_, err := p.Publish(context.Background(), "a1", 5, "x")
		require.ErrorContains(t, err, "starting transaction")
	})
	t.Run("commit failure", func(t *testing.T) {
		p, mock := newMock(t)
		expectLock(mock, 5)
		mock.ExpectCommit().WillReturnError(errors.New("boom"))
		_, err := p.Publish(context.Background(), "a1", 5, "x")
		require.ErrorContains(t, err, "committing")
	})
}

func TestUnpublish(t *testing.T) {
	t.Run("clears and records", func(t *testing.T) {
		p, mock := newMock(t)
		expectLock(mock, 3)
		mock.ExpectExec(regexp.QuoteMeta(clearPublishedSQL)).WithArgs("a1").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec(insertEvent).WithArgs("a1", KindPublished, "3", "", "", "owner@example.com", false).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()
		had, err := p.Unpublish(context.Background(), "a1", "owner@example.com")
		require.NoError(t, err)
		assert.True(t, had)
		require.NoError(t, mock.ExpectationsWereMet())
	})
	t.Run("nothing published writes nothing", func(t *testing.T) {
		p, mock := newMock(t)
		expectLock(mock, 0)
		mock.ExpectCommit()
		had, err := p.Unpublish(context.Background(), "a1", "x")
		require.NoError(t, err)
		assert.False(t, had)
		require.NoError(t, mock.ExpectationsWereMet())
	})
	t.Run("clear failure", func(t *testing.T) {
		p, mock := newMock(t)
		expectLock(mock, 3)
		mock.ExpectExec(regexp.QuoteMeta(clearPublishedSQL)).WillReturnError(errors.New("boom"))
		mock.ExpectRollback()
		_, err := p.Unpublish(context.Background(), "a1", "x")
		require.ErrorContains(t, err, "stopping the published version")
	})
}

// fakeStore records what the service asked of it.
type fakeStore struct {
	published, version int
	unpublished        bool
	err                error
}

func (f *fakeStore) Publish(_ context.Context, _ string, version int, _ string) (int, error) {
	if f.err != nil {
		return 0, f.err
	}
	f.version = version
	if version == 0 {
		version = 9
	}
	f.published = version
	return version, nil
}

func (f *fakeStore) PublishLatest(ctx context.Context, id string, _ int, by string) (int, error) {
	return f.Publish(ctx, id, 0, by)
}

func (f *fakeStore) Unpublish(context.Context, string, string) (bool, error) {
	f.unpublished = true
	return true, f.err
}

type fakeStatus struct {
	set []assetstatus.Change
	err error
}

func (f *fakeStatus) Set(_ context.Context, _ string, c assetstatus.Change) error {
	f.set = append(f.set, c)
	return f.err
}

func TestService_PublishingMarksANewOrDraftAssetPublished(t *testing.T) {
	for name, tc := range map[string]struct {
		status *portaldomain.AssetStatus
		marks  bool
	}{
		"no status":  {nil, true},
		"empty":      {&portaldomain.AssetStatus{}, true},
		"draft":      {&portaldomain.AssetStatus{Value: portaldomain.StatusDraft}, true},
		"published":  {&portaldomain.AssetStatus{Value: portaldomain.StatusPublished}, false},
		"deprecated": {&portaldomain.AssetStatus{Value: portaldomain.StatusDeprecated}, false},
	} {
		t.Run(name, func(t *testing.T) {
			status := &fakeStatus{}
			svc := &Service{Store: &fakeStore{}, Status: status, SetsStatus: true}
			got, err := svc.Publish(context.Background(), &portaldomain.Asset{ID: "a1", Status: tc.status}, 3, "owner@example.com")
			require.NoError(t, err)
			assert.Equal(t, 3, got)
			if tc.marks {
				require.Len(t, status.set, 1)
				assert.Equal(t, assetstatus.Change{Status: portaldomain.StatusPublished, Actor: "owner@example.com"}, status.set[0])
			} else {
				assert.Empty(t, status.set, "a %s asset keeps its status", name)
			}
		})
	}
}

func TestService_Rules(t *testing.T) {
	t.Run("a released asset is refused before the store", func(t *testing.T) {
		store := &fakeStore{}
		svc := &Service{Store: store}
		_, err := svc.Publish(context.Background(), &portaldomain.Asset{ID: "a1", ReleasedVersion: 2}, 3, "x")
		require.ErrorIs(t, err, ErrReleased)
		assert.Zero(t, store.published)
	})
	t.Run("the status hook off leaves the status", func(t *testing.T) {
		status := &fakeStatus{}
		svc := &Service{Store: &fakeStore{}, Status: status}
		_, err := svc.Publish(context.Background(), &portaldomain.Asset{ID: "a1"}, 3, "x")
		require.NoError(t, err)
		assert.Empty(t, status.set)
	})
	t.Run("a store refusal is returned and no status is set", func(t *testing.T) {
		status := &fakeStatus{}
		svc := &Service{Store: &fakeStore{err: ErrInvalid}, Status: status, SetsStatus: true}
		_, err := svc.Publish(context.Background(), &portaldomain.Asset{ID: "a1"}, 3, "x")
		require.ErrorIs(t, err, ErrInvalid)
		assert.Empty(t, status.set)
	})
	t.Run("a status failure is reported with the version published", func(t *testing.T) {
		svc := &Service{Store: &fakeStore{}, Status: &fakeStatus{err: errors.New("boom")}, SetsStatus: true}
		got, err := svc.Publish(context.Background(), &portaldomain.Asset{ID: "a1"}, 3, "x")
		require.ErrorContains(t, err, "marking the asset published")
		assert.Equal(t, 3, got)
	})
	t.Run("unpublishing leaves the status alone", func(t *testing.T) {
		status := &fakeStatus{}
		store := &fakeStore{}
		svc := &Service{Store: store, Status: status, SetsStatus: true}
		had, err := svc.Unpublish(context.Background(), &portaldomain.Asset{ID: "a1"}, "x")
		require.NoError(t, err)
		assert.True(t, had)
		assert.True(t, store.unpublished)
		assert.Empty(t, status.set)
	})
}

func TestVersionText(t *testing.T) {
	assert.Empty(t, versionText(0))
	assert.Equal(t, "4", versionText(4))
}
