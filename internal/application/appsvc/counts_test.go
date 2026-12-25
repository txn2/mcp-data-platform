package appsvc

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appdiagram"
	"github.com/txn2/mcp-data-platform/internal/application/applisting"
	"github.com/txn2/mcp-data-platform/internal/application/appschema"
)

func TestCounts(t *testing.T) {
	st := &Status{
		Problems: []string{"a", "b"}, Pending: make([]application.PinChange, 3),
		Findings: []appdiagram.Finding{{Blocks: true}, {}},
	}
	assert.Equal(t, applisting.Counts{Known: true, Problems: 2, Blocking: 1, Unreleased: 3, Migrations: []applisting.PendingMigrations{}}, st.Counts())

	st.Schema = &SchemaView{Pending: []int{4}}
	assert.Equal(t, []applisting.PendingMigrations{{Pending: 1}}, st.Counts().Migrations, "an application with no environments")

	st.Schema.Environments = []EnvironmentSchema{{Environment: "dev"}, {Environment: "prod", Pending: []int{4, 5}}}
	assert.Equal(t, []applisting.PendingMigrations{{Environment: "dev"}, {Environment: "prod", Pending: 2}}, st.Counts().Migrations)
	assert.True(t, st.Counts().Known)

	st.Schema.Environments[1].Problem = "unreachable"
	assert.False(t, st.Counts().Known, "migrations that could not be read are not none")
	st.Schema.Environments, st.Schema.Problem = nil, "unreachable"
	assert.False(t, st.Counts().Known)
}

// downSchema does not answer for one schema until its caller gives up, as a
// database that is down does not.
type downSchema struct {
	*fakeSchema
	schema string
}

func (d *downSchema) State(ctx context.Context, conn, schema string) (*appschema.State, error) {
	if schema != d.schema {
		return d.fakeSchema.State(ctx, conn, schema)
	}
	<-ctx.Done()
	return nil, ctx.Err() //nolint:wrapcheck // a fake
}

func TestList_OneUnreachableDatabaseHoldsUpNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc, store, _, _, schema := fixture()
		svc.Schema = &downSchema{schema, "down"}
		defer time.Sleep(time.Hour) // the reads in the background reach their limit
		for id, s := range map[string]string{"app_1": "up", "app_2": "down", "app_3": ""} {
			store.apps[id] = &application.Application{ID: id, Name: id, Connection: "orders", Schema: s}
		}
		began := time.Now()
		list, err := svc.List(t.Context())
		require.NoError(t, err)
		assert.Less(t, time.Since(began), time.Second)
		require.Len(t, list, 3)
		for _, a := range list {
			if a.ID == "app_2" {
				assert.Equal(t, applisting.Unknown(), a.Counts)
				assert.Equal(t, applisting.StateReading, a.CountsState)
				assert.Nil(t, a.CountsReadAt, "nothing was read yet")
				continue
			}
			st, err := svc.StatusOf(t.Context(), a.ID)
			require.NoError(t, err)
			assert.Equal(t, st.Counts(), a.Counts, "as get reports it")
			assert.True(t, a.Counts.Known)
		}
	})
}

// Any number of applications nothing answers for are listed within a second.
func TestList_IsBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc, store, _, _, schema := fixture()
		svc.Schema = &downSchema{schema, "down"}
		defer time.Sleep(time.Hour) // the reads in the background reach their limit
		for i := range 40 {
			id := fmt.Sprintf("app_%02d", i)
			store.apps[id] = &application.Application{ID: id, Name: id, Connection: "orders", Schema: "down"}
		}
		began := time.Now()
		list, err := svc.List(t.Context())
		require.NoError(t, err)
		assert.Less(t, time.Since(began), time.Second)
		for _, a := range list {
			assert.False(t, a.Counts.Known)
		}
	})
}

func TestList_AStoreThatCannotListFails(t *testing.T) {
	svc, store, _, _, _ := fixture()
	svc.Store = &unlisted{store}
	_, err := svc.List(context.Background())
	require.ErrorContains(t, err, "down")
}

type unlisted struct{ *memStore }

func (*unlisted) List(context.Context) ([]application.Application, error) {
	return nil, errors.New("down")
}

func (*unlisted) Page(context.Context, int, int) ([]application.Application, int, error) {
	return nil, 0, errors.New("down")
}

// A page counts its own applications alone, and says how many there are.
func TestPage_CountsOnlyItsApplications(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc, store, _, _, schema := fixture()
		read := &countingSchema{Schema: schema, read: map[string]bool{}}
		svc.Schema = read
		for i := range 30 {
			id := fmt.Sprintf("app_%02d", i)
			store.apps[id] = &application.Application{
				ID: id, Name: id, Connection: "orders", Schema: id,
				Parts: []application.Part{{Kind: application.KindSchema, ID: "orders/" + id}},
			}
		}
		page, total, err := svc.Page(t.Context(), 10, 20)
		require.NoError(t, err)
		assert.Equal(t, 30, total)
		require.Len(t, page, 10)
		assert.Equal(t, "app_20", page[0].Name)
		assert.Equal(t, 1, page[0].PartCount)
		assert.NotNil(t, page[0].Environments)
		read.mu.Lock()
		defer read.mu.Unlock()
		want := map[string]bool{}
		for _, a := range page {
			want[a.ID] = true
		}
		assert.Equal(t, want, read.read, "the page's applications are read, and no others")
	})
}

func TestPage_AStoreThatCannotListFails(t *testing.T) {
	svc, store, _, _, _ := fixture()
	svc.Store = &unlisted{store}
	_, _, err := svc.Page(context.Background(), 10, 0)
	require.ErrorContains(t, err, "down")
}

// countingSchema remembers which schemas were read.
type countingSchema struct {
	Schema
	mu   sync.Mutex
	read map[string]bool
}

func (c *countingSchema) State(ctx context.Context, connection, schema string) (*appschema.State, error) {
	c.mu.Lock()
	c.read[schema] = true
	c.mu.Unlock()
	return c.Schema.State(ctx, connection, schema)
}
