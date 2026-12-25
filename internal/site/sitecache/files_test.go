package sitecache

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var hexName = regexp.MustCompile(`^[0-9a-f]{64}$`)

func held(c *Files, key string) bool {
	_, ok := c.Get(key)
	return ok
}

// cost is what holding bodies of these lengths under one-letter keys takes.
func cost(lengths ...int64) int64 {
	var total int64
	for _, n := range lengths {
		total += n + 1 + entryOverhead
	}
	return total
}

func TestFiles_EvictsTheLeastRecentlyReadByBytes(t *testing.T) {
	c := NewFiles(cost(4, 4), "", 0)
	c.Put("a", []byte("aaaa"))
	c.Put("b", []byte("bbbb"))
	require.True(t, held(c, "a"), "reading a makes b the least recent")
	c.Put("c", []byte("cccc"))

	assert.False(t, held(c, "b"))
	assert.True(t, held(c, "a"))
	assert.True(t, held(c, "c"))
	assert.Equal(t, cost(4, 4), c.Used())
}

func TestFiles_AnItemOverTheLimitIsNotHeld(t *testing.T) {
	c := NewFiles(cost(4), "", 0)
	c.Put("b", []byte("12345"))
	assert.False(t, held(c, "b"))
	assert.Zero(t, c.Used())
}

func TestFiles_AnItemOverTheMemoryItemBoundIsNotHeld(t *testing.T) {
	c := NewFiles(MaxMemoryItem*2, "", 0)
	c.Put("big", make([]byte, MaxMemoryItem+1))
	assert.False(t, held(c, "big"))
	c.Put("fits", make([]byte, MaxMemoryItem))
	assert.True(t, held(c, "fits"))
}

func TestFiles_APutOfAHeldKeyCountsOnce(t *testing.T) {
	c := NewFiles(cost(100), "", 0)
	c.Put("a", []byte("aaaa"))
	c.Put("a", []byte("aaaa"))
	assert.Equal(t, cost(4), c.Used())
}

func readAndClose(t *testing.T, f *os.File) string {
	t.Helper()
	defer func() { _ = f.Close() }()
	body, err := io.ReadAll(f)
	require.NoError(t, err)
	return string(body)
}

func TestFiles_DiskWriteAndRead(t *testing.T) {
	dir := t.TempDir()
	c := NewFiles(100, dir, 1000)

	assert.Nil(t, c.OpenDisk("nothing"), "a key with no copy")

	c.WriteDisk("k", []byte("hello"))
	f := c.OpenDisk("k")
	require.NotNil(t, f)
	assert.Equal(t, "hello", readAndClose(t, f))

	info, err := os.Stat(c.diskPath("k"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(filePerm), info.Mode().Perm())

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1, "no temporary file stays behind")
	assert.Equal(t, int64(5), c.diskUsed)
}

func TestFiles_ScansWhatADirectoryAlreadyHolds(t *testing.T) {
	dir := t.TempDir()
	NewFiles(100, dir, 1000).WriteDisk("k", []byte("12345"))
	assert.Equal(t, int64(5), NewFiles(100, dir, 1000).diskUsed)
}

func TestFiles_ADiskCopyOverTheItemBoundIsNotWritten(t *testing.T) {
	dir := t.TempDir()
	c := NewFiles(100, dir, MaxDiskItem*2)
	c.WriteDisk("huge", make([]byte, MaxDiskItem+1))
	assert.Nil(t, c.OpenDisk("huge"))
}

func TestFiles_ADirectoryThatCannotBeMadeTurnsTheDiskOff(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "a-file")
	require.NoError(t, os.WriteFile(blocker, []byte("x"), filePerm))

	c := NewFiles(100, filepath.Join(blocker, "under"), 1000)
	assert.Empty(t, c.dir)
	c.WriteDisk("k", []byte("hello"))
	assert.Nil(t, c.OpenDisk("k"))
}

func TestFiles_NoDirectoryIsNoDiskCache(t *testing.T) {
	c := NewFiles(100, "", 1000)
	c.WriteDisk("k", []byte("hello"))
	assert.Nil(t, c.OpenDisk("k"))
	assert.Zero(t, c.diskUsed)
}

func age(t *testing.T, c *Files, key string, by time.Duration) {
	t.Helper()
	when := time.Now().Add(-by)
	require.NoError(t, os.Chtimes(c.diskPath(key), when, when))
}

func TestFiles_EvictsTheLeastRecentlyUsedFromDisk(t *testing.T) {
	dir := t.TempDir()
	c := NewFiles(100, dir, 100)
	c.WriteDisk("old", make([]byte, 60))
	age(t, c, "old", time.Hour)

	c.WriteDisk("new", make([]byte, 60))

	assert.Nil(t, c.OpenDisk("old"), "past the limit, the oldest file goes")
	f := c.OpenDisk("new")
	require.NotNil(t, f)
	_ = f.Close()
	assert.Equal(t, int64(60), c.diskUsed)
}

func TestFiles_EvictionLeavesTheDiskUnderTheTarget(t *testing.T) {
	dir := t.TempDir()
	c := NewFiles(100, dir, 100)
	for i, key := range []string{"a", "b", "c", "d"} {
		c.WriteDisk(key, make([]byte, 30))
		age(t, c, key, time.Duration(10-i)*time.Hour)
	}
	assert.LessOrEqual(t, c.diskUsed, c.diskMax*diskEvictTo/100)
	assert.Nil(t, c.OpenDisk("a"))
}

func TestFiles_ReadingAFileKeepsItAgainstEviction(t *testing.T) {
	dir := t.TempDir()
	c := NewFiles(100, dir, 100)
	c.WriteDisk("read", make([]byte, 60))
	age(t, c, "read", 2*time.Hour)
	c.diskMax = 1000
	c.WriteDisk("unread", make([]byte, 30))
	age(t, c, "unread", time.Hour)

	f := c.OpenDisk("read")
	require.NotNil(t, f)
	_ = f.Close()

	c.diskMax = 70
	c.evictDisk()

	assert.Nil(t, c.OpenDisk("unread"))
	f = c.OpenDisk("read")
	require.NotNil(t, f)
	_ = f.Close()
}

func TestFiles_AKeyCanNeverNameAPathOfItsOwn(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "cache")
	c := NewFiles(100, dir, 1000)

	for _, key := range []string{
		"../../etc/passwd",
		"../escape",
		"/etc/passwd",
		`..\..\windows`,
		"a/b/c",
		strings.Repeat("x", 4096),
		"",
	} {
		t.Run(key, func(t *testing.T) {
			p := c.diskPath(key)
			assert.Equal(t, dir, filepath.Dir(p))
			assert.Regexp(t, hexName, filepath.Base(p))
		})
	}

	c.WriteDisk("../escape", []byte("contained"))
	f := c.OpenDisk("../escape")
	require.NotNil(t, f)
	assert.Equal(t, "contained", readAndClose(t, f))

	entries, err := os.ReadDir(parent)
	require.NoError(t, err)
	require.Len(t, entries, 1, "nothing was written beside the cache directory")
	assert.Equal(t, "cache", entries[0].Name())
}

func TestFiles_ASubdirectoryIsNotCountedAsACopy(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "sub"), diskPerm))
	c := NewFiles(100, dir, 1000)
	assert.Empty(t, c.diskFiles())
}
