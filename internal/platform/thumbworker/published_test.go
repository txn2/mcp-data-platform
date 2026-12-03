package thumbworker

import (
	"context"
	"errors"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

type versionsAt map[int]*portaldomain.AssetVersion

func (v versionsAt) GetByVersion(_ context.Context, _ string, n int) (*portaldomain.AssetVersion, error) {
	if got, ok := v[n]; ok {
		return got, nil
	}
	return nil, errors.New("no such version")
}

// TestDrawAsset_TheTileIsDrawnFromTheVersionReadersAreServed holds #2510: an
// asset whose version 3 is published while 5 is newest is drawn from version
// 3 and recorded against it, so its tile is what a reader opens.
func TestDrawAsset_TheTileIsDrawnFromTheVersionReadersAreServed(t *testing.T) {
	d, assets, blobs := &fakeDrawer{}, &fakeAssets{}, newBlobs()
	a := asset("a1", "text/html", 5)
	a.PublishedVersion = 3
	v3Key := "artifacts/owner/a1/v3/content"
	blobs.objects[bucket+"/"+v3Key] = []byte("<p>v3</p>")
	w := worker(d, assets, blobs)
	w.deps.Versions = versionsAt{3: {Version: 3, S3Bucket: bucket, S3Key: v3Key, ContentType: "text/html"}}

	if err := w.drawAsset(context.Background(), a); err != nil {
		t.Fatalf("drawAsset: %v", err)
	}
	u := assets.updates["a1"]
	want := portaldomain.DeriveThumbnailKeyVariant(v3Key, portaldomain.ThumbnailVariantLight)
	if u.ThumbnailS3Key == nil || *u.ThumbnailS3Key != want || *u.ThumbnailVersion != 3 {
		t.Fatalf("recorded key/version = %v/%v, want %s/3", u.ThumbnailS3Key, u.ThumbnailVersion, want)
	}

	// A published version that can no longer be read is never drawn from the
	// newest in its place.
	d2, assets2 := &fakeDrawer{}, &fakeAssets{}
	w2 := worker(d2, assets2, blobs)
	w2.deps.Versions = versionsAt{}
	if err := w2.drawAsset(context.Background(), a); err == nil {
		t.Fatal("an unreadable published version was drawn")
	}
	if len(d2.pages) != 0 {
		t.Fatal("the newest version was drawn in the published version's place")
	}
}
