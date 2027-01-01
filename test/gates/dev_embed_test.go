package gates

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// devEmbed runs scripts/dev-embed.sh in a root holding the embed files named,
// with a make that records its arguments and fails when told to. It returns
// the output, whether it passed, and what make was asked to do.
func devEmbed(t *testing.T, present []string, makeFails bool) (out string, ok bool, made string) {
	t.Helper()
	root := t.TempDir()
	script, err := os.ReadFile("../../scripts/dev-embed.sh")
	require(t, err)
	writeFile(t, root, "scripts/dev-embed.sh", string(script))
	for i, rel := range present {
		writeFile(t, root, rel, "built\n")
		at := time.Now().Add(time.Duration(i-len(present)) * time.Minute) // written in the order named
		require(t, os.Chtimes(filepath.Join(root, rel), at, at))
	}
	calls := filepath.Join(t.TempDir(), "make-calls")
	fake := "#!/bin/sh\necho \"$@\" >> " + calls + "\necho npm output\n"
	if makeFails {
		fake += "echo 'vite: build failed'\nexit 2\n"
	}
	writeFile(t, root, "fake-make", fake)
	require(t, os.Chmod(filepath.Join(root, "fake-make"), 0o700)) // #nosec G302 -- a test fixture the test runs
	cmd := exec.CommandContext(t.Context(), "bash", "scripts/dev-embed.sh")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "MAKE="+filepath.Join(root, "fake-make"))
	b, err := cmd.CombinedOutput()
	data, _ := os.ReadFile(calls) // #nosec G304 -- a file under t.TempDir()
	return string(b), err == nil, strings.TrimSpace(string(data))
}

const (
	embedUI     = "internal/ui/dist/index.html"
	embedViewer = "internal/contentviewer/dist/.vite/manifest.json"
)

// TestDevEmbedBuildsAnEmptyEmbed pins #2548's third ask: the stack is never
// compiled from the empty embed make verify's embed-clean leaves. Either half
// missing builds the portal; both present builds nothing; a failed build fails
// and shows why.
func TestDevEmbedBuildsAnEmptyEmbed(t *testing.T) {
	t.Parallel()
	out, ok, made := devEmbed(t, []string{embedUI, embedViewer}, false)
	if !ok || made != "" || out != "" {
		t.Errorf("with both builds in place: ok=%v, make %q, output %q; want nothing done", ok, made, out)
	}
	for _, present := range [][]string{nil, {embedUI}, {embedViewer}} {
		out, ok, made = devEmbed(t, present, false)
		if !ok || made != "--no-print-directory frontend-build" {
			t.Errorf("with only %v: ok=%v, make %q\n%s", present, ok, made, out)
		}
		if !strings.Contains(out, "missing") || !strings.Contains(out, "dev-embed: built") {
			t.Errorf("with only %v the script did not say what it built:\n%s", present, out)
		}
	}
	out, ok, _ = devEmbed(t, nil, true)
	assertOutput(t, out, ok, expect{pass: false, want: []string{"make frontend-build failed", "vite: build failed"}})
}

// TestDevStackBuildsTheEmbedBeforeEachCompile pins where it runs: make dev
// before it compiles the server, and air (both replicas) before each rebuild.
// Every dev build goes through scripts/dev-build.sh, which builds the embed and
// then compiles with the commit stamped, so both replicas name one build
// (#2727); a build that bypasses it is refused here.
func TestDevStackBuildsTheEmbedBeforeEachCompile(t *testing.T) {
	t.Parallel()
	start := readRepoFile(t, "dev/start.sh")
	embed := strings.Index(start, "bash scripts/dev-embed.sh ||")
	compile := strings.Index(start, `if ! bash scripts/dev-build.sh ./build/air/mcp-data-platform`)
	if embed < 0 || compile < 0 || embed > compile {
		t.Errorf("dev/start.sh must run scripts/dev-embed.sh before it compiles the server (embed at %d, compile at %d)", embed, compile)
	}
	if !strings.Contains(start, `-build.cmd "bash scripts/dev-build.sh ./build/air-b/`) {
		t.Error("the second replica's air rebuilds without scripts/dev-build.sh")
	}
	if !strings.Contains(readRepoFile(t, "dev/.air.toml"), `cmd = "bash scripts/dev-build.sh `) {
		t.Error("dev/.air.toml rebuilds without scripts/dev-build.sh")
	}
	if strings.Contains(start, "go build -o ./build/air") {
		t.Error("dev/start.sh compiles a replica without scripts/dev-build.sh, so it names no commit")
	}
	build := readRepoFile(t, "scripts/dev-build.sh")
	e, c := strings.Index(build, "bash scripts/dev-embed.sh"), strings.Index(build, "go build")
	if e < 0 || c < 0 || e > c || !strings.Contains(build, "internal/buildinfo.Commit=") {
		t.Error("scripts/dev-build.sh must build the embed, then compile with the commit stamped")
	}
}

// TestDevEmbedBuildsOnceWhenBothReplicasAsk: both replicas' air rebuild at
// once after one edit, and two frontend-builds at a time ran two npm ci over
// one ui/node_modules, each deleting what the other installed. Run together,
// one builds and the other waits and finds the embed built. The mkdir they find
// succeeds on a directory that is already there, as the one of uutils coreutils
// 0.10 (Ubuntu 26.04) does when another process makes the directory between its
// look and its own attempt, so the lock may not be a directory.
func TestDevEmbedBuildsOnceWhenBothReplicasAsk(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	script, err := os.ReadFile("../../scripts/dev-embed.sh")
	require(t, err)
	writeFile(t, root, "scripts/dev-embed.sh", string(script))
	calls := filepath.Join(t.TempDir(), "make-calls")
	// The fake build takes long enough that the second run starts while the
	// first holds the lock, then writes the embed.
	fake := "#!/bin/sh\necho build >> " + calls + "\nsleep 2\nmkdir -p internal/ui/dist internal/contentviewer/dist/.vite\n" +
		"echo built > " + embedUI + "\necho built > " + embedViewer + "\n"
	writeFile(t, root, "fake-make", fake)
	require(t, os.Chmod(filepath.Join(root, "fake-make"), 0o700)) // #nosec G302 -- a test fixture the test runs
	writeFile(t, root, "bin/mkdir", "#!/bin/sh\nexec /bin/mkdir -p \"$@\"\n")
	require(t, os.Chmod(filepath.Join(root, "bin", "mkdir"), 0o700)) // #nosec G302 -- a test fixture the test runs
	run := func() *exec.Cmd {
		cmd := exec.CommandContext(t.Context(), "bash", "scripts/dev-embed.sh")
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "MAKE="+filepath.Join(root, "fake-make"), "PATH="+filepath.Join(root, "bin")+":"+os.Getenv("PATH"))
		return cmd
	}
	first, second := run(), run()
	require(t, first.Start())
	require(t, second.Start())
	if err := first.Wait(); err != nil {
		t.Errorf("first run: %v", err)
	}
	if err := second.Wait(); err != nil {
		t.Errorf("second run: %v", err)
	}
	data, _ := os.ReadFile(calls) // #nosec G304 -- a file under t.TempDir()
	if n := strings.Count(string(data), "build"); n != 1 {
		t.Errorf("frontend-build ran %d times; want once", n)
	}
	if _, err := os.Stat(filepath.Join(root, "build", "dev-embed.lock")); !os.IsNotExist(err) {
		t.Errorf("the lock is left behind: %v", err)
	}
}

// TestDevEmbedRebuildsAStalePortal: make dev (DEV_EMBED_FRESH=1) rebuilds an
// embed older than the portal's sources, and air's rebuilds do not (#3049).
func TestDevEmbedRebuildsAStalePortal(t *testing.T) {
	const source = "ui/src/App.tsx"
	for _, c := range []struct {
		name, fresh string
		files       []string
		builds      bool
	}{
		{"make dev, sources newer", "1", []string{embedUI, embedViewer, source}, true},
		{"make dev, embed newer", "1", []string{source, embedViewer, embedUI}, false},
		{"air, sources newer", "", []string{embedUI, embedViewer, source}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("DEV_EMBED_FRESH", c.fresh)
			out, ok, made := devEmbed(t, c.files, false)
			if !ok || (made != "") != c.builds {
				t.Errorf("ok=%v, make %q, want a build: %v\n%s", ok, made, c.builds, out)
			}
		})
	}
}
