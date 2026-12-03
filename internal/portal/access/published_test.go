package access

import (
	"context"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// TestVersionReach_ReadersStopAtThePublishedVersion holds #2510: on an asset
// whose version 3 is published and version 5 is newest, the owner and editors
// read every version, and a reader reads version 3, with history up to it
// only when their persona allows history.
func TestVersionReach_ReadersStopAtThePublishedVersion(t *testing.T) {
	asset := &portaldomain.Asset{ID: "a1", OwnerID: "owner", CurrentVersion: 5, PublishedVersion: 3}
	reader := &User{UserID: "reader", Roles: []string{"r"}}
	on := true
	history := func([]string) persona.PortalAccess { return persona.PortalAccess{History: &on} }
	for _, tc := range []struct {
		name        string
		shares      sharesFor
		user        *User
		portal      func([]string) persona.PortalAccess
		newest      int
		seesHistory bool
		edits       bool
		readable    []int
		refused     []int
	}{
		{"the owner", sharesFor{}, &User{UserID: "owner"}, nil, 5, true, true, []int{1, 3, 4, 5, 6}, []int{0}},
		{"a direct editor", sharesFor{direct: portaldomain.PermissionEditor}, reader, nil, 5, true, true, []int{1, 4, 5}, nil},
		{"a collection editor", sharesFor{viaCollection: portaldomain.PermissionEditor}, reader, nil, 5, true, true, []int{4, 5}, nil},
		{"a viewer", sharesFor{direct: portaldomain.PermissionViewer}, reader, nil, 3, false, false, []int{3}, []int{1, 2, 4, 5, 6}},
		{"a viewer with history", sharesFor{direct: portaldomain.PermissionViewer}, reader, history, 3, true, false, []int{1, 2, 3}, []int{4, 5, 6}},
		{"nobody", sharesFor{}, nil, history, 0, false, false, []int{3}, []int{1, 5}},
	} {
		c := New(Config{Shares: tc.shares, PortalPermissions: tc.portal})
		ctx := context.Background()
		newest, seesHistory := c.VersionReach(ctx, asset, tc.user)
		if newest != tc.newest || seesHistory != tc.seesHistory {
			t.Errorf("%s: reach (%d, %v), want (%d, %v)", tc.name, newest, seesHistory, tc.newest, tc.seesHistory)
		}
		if got := c.EditsAsset(ctx, asset, tc.user); got != tc.edits {
			t.Errorf("%s: edits %v, want %v", tc.name, got, tc.edits)
		}
		for _, v := range tc.readable {
			if !c.MayReadVersion(ctx, asset, tc.user, v) {
				t.Errorf("%s: version %d refused", tc.name, v)
			}
		}
		for _, v := range tc.refused {
			if c.MayReadVersion(ctx, asset, tc.user, v) {
				t.Errorf("%s: version %d allowed", tc.name, v)
			}
		}
	}
	if New(Config{}).MayReadVersion(context.Background(), nil, reader, 1) {
		t.Error("no asset answered true")
	}
	if n, h := New(Config{}).VersionReach(context.Background(), nil, reader); n != 0 || h {
		t.Error("no asset has a reach")
	}
}

// A release's pin is what everyone reads; a published version older than it
// changes nothing.
func TestVersionReach_AReleasePinIsServedToReaders(t *testing.T) {
	asset := &portaldomain.Asset{ID: "a1", OwnerID: "owner", CurrentVersion: 5, PublishedVersion: 3, ReleasedVersion: 4}
	c := New(Config{Shares: sharesFor{direct: portaldomain.PermissionViewer}})
	reader := &User{UserID: "reader"}
	if !c.MayReadVersion(context.Background(), asset, reader, 4) {
		t.Error("the release's version is refused")
	}
	if c.MayReadVersion(context.Background(), asset, reader, 3) {
		t.Error("a reader without history read the published version under a release")
	}
}
