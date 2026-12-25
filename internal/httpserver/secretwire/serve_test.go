package secretwire

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// servingKit is a toolkit of one kind that records what is added to it.
type servingKit struct {
	registry.Toolkit
	kind string
	fail error

	mu    sync.Mutex
	added map[string]map[string]any
}

func (k *servingKit) Kind() string                              { return k.kind }
func (*servingKit) HasConnection(string) bool                   { return false }
func (*servingKit) RemoveConnection(string) error               { return nil }
func (*servingKit) ListConnections() []toolkit.ConnectionDetail { return nil }
func (k *servingKit) AddConnection(name string, cfg map[string]any) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.fail != nil {
		return k.fail
	}
	if k.added == nil {
		k.added = map[string]map[string]any{}
	}
	k.added[name] = cfg
	return nil
}

type kits []registry.Toolkit

func (k kits) All() []registry.Toolkit { return k }

// rows is a connection store that answers a list and, for each name, its row
// as it is when it is read again.
type rows struct {
	platform.ConnectionStore
	list    []platform.ConnectionInstance
	now     map[string]*platform.ConnectionInstance
	listErr error
	getErr  map[string]error
}

func (r rows) List(context.Context) ([]platform.ConnectionInstance, error) { return r.list, r.listErr }

func (r rows) Get(_ context.Context, _, name string) (*platform.ConnectionInstance, error) {
	if err := r.getErr[name]; err != nil {
		return nil, err
	}
	return r.now[name], nil
}

// TestSecretFilledServesTheConnectionsNamingIt: entering a value puts into
// service, here and on every replica, each connection that names the secret,
// from its row as it is now and on the configuration it runs on, and no other
// connection (#3199).
func TestSecretFilledServesTheConnectionsNamingIt(t *testing.T) {
	naming := func(name, secret string) platform.ConnectionInstance {
		return platform.ConnectionInstance{Kind: "trino", Name: name, Config: map[string]any{"password": "{{secret:" + secret + "}}"}}
	}
	list := []platform.ConnectionInstance{
		naming("warehouse", "wh-key"), naming("changed", "wh-key"), naming("deleted", "wh-key"), naming("gone", "wh-key"),
		naming("unreadable", "wh-key"), naming("other", "another-key"),
		{Kind: "trino", Name: "declared"},
	}
	changed := naming("changed", "wh-key")
	changed.Config["host"] = "moved.example.com"
	store := rows{
		list: list,
		now:  map[string]*platform.ConnectionInstance{"warehouse": &list[0], "changed": &changed, "declared": &list[6]},
		getErr: map[string]error{
			"unreadable": errors.New("down"), "gone": platform.ErrConnectionNotFound,
		},
	}
	kit := &servingKit{kind: "trino"}
	var mu sync.Mutex
	var announced []string
	service := connectionService{
		connections: store, toolkits: kits{kit},
		served: func(inst *platform.ConnectionInstance) map[string]any {
			if inst.Name == "declared" {
				return map[string]any{"password": "{{secret:wh-key}}", "host": "file.example.com"}
			}
			return inst.Config
		},
		announce: func(kind, name string, op platform.ConnectionReloadOp) {
			mu.Lock()
			defer mu.Unlock()
			announced = append(announced, op.String()+" "+kind+"/"+name)
		},
	}
	service.secretChanged(context.Background(), "wh-key", true)
	slices.Sort(announced)
	want := []string{"upsert trino/changed", "upsert trino/declared", "upsert trino/warehouse"}
	assert.Equal(t, want, announced)
	assert.Equal(t, map[string]map[string]any{
		"warehouse": list[0].Config, "changed": changed.Config,
		"declared": {"password": "{{secret:wh-key}}", "host": "file.example.com"},
	}, kit.added)

	// One that cannot be opened here is still announced: another replica may
	// reach what this one cannot, and the next call tries it again.
	announced, kit.fail = nil, errors.New("no such host")
	service.secretChanged(context.Background(), "wh-key", true)
	slices.Sort(announced)
	assert.Equal(t, want, announced)

	// A list that cannot be read changes nothing.
	announced = nil
	service.connections = rows{listErr: errors.New("down")}
	service.secretChanged(context.Background(), "wh-key", true)
	assert.Empty(t, announced)
}

// TestAChangedSecretReachesTheConnectionsThatHoldIt: a replaced value is served
// again only where it was read once; the others read it for every request.
func TestAChangedSecretReachesTheConnectionsThatHoldIt(t *testing.T) {
	list := []platform.ConnectionInstance{
		{Kind: "trino", Name: "warehouse", Config: map[string]any{"password": "{{secret:shared-key}}"}},
		{Kind: "api", Name: "shop", Config: map[string]any{"credential": "{{secret:shared-key}}"}},
	}
	trino, api := &servingKit{kind: "trino"}, &servingKit{kind: "api"}
	service := connectionService{
		connections: rows{list: list, now: map[string]*platform.ConnectionInstance{"warehouse": &list[0], "shop": &list[1]}},
		toolkits:    kits{trino, api},
		served:      func(inst *platform.ConnectionInstance) map[string]any { return inst.Config },
		announce:    func(string, string, platform.ConnectionReloadOp) {},
	}
	service.secretChanged(context.Background(), "shared-key", false)
	assert.Contains(t, trino.added, "warehouse")
	assert.Empty(t, api.added)
	service.secretChanged(context.Background(), "shared-key", true)
	assert.Contains(t, api.added, "shop")
}
