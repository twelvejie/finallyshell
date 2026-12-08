package remotefs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pkg/sftp"
)

// delay copies src to dst, each chunk d after it was read, as a link whose
// one way takes d: chunks wait in line, not for each other.
func delay(dst io.WriteCloser, src io.Reader, d time.Duration) {
	type chunk struct {
		at   time.Time
		data []byte
	}
	queue := make(chan chunk, 1<<16)
	go func() {
		for c := range queue {
			time.Sleep(time.Until(c.at))
			dst.Write(c.data)
		}
		dst.Close()
	}()
	buf := make([]byte, 64<<10)
	for {
		n, err := src.Read(buf)
		if n > 0 {
			queue <- chunk{time.Now().Add(d), bytes.Clone(buf[:n])}
		}
		if err != nil {
			close(queue)
			return
		}
	}
}

// slowTestClient is newTestClient over a link with a round trip of rtt.
func slowTestClient(t *testing.T, rtt time.Duration) *sftp.Client {
	t.Helper()
	// client -> (cw, cr2) -> delay -> (sw2, sr) -> server, and back.
	cr2, cw := io.Pipe()
	sr, sw2 := io.Pipe()
	sr2, sw := io.Pipe()
	cr, cw2 := io.Pipe()
	go delay(sw2, cr2, rtt/2)
	go delay(cw2, sr2, rtt/2)
	server, err := sftp.NewServer(struct {
		io.Reader
		io.WriteCloser
	}{sr, sw})
	if err != nil {
		t.Fatal(err)
	}
	go server.Serve()
	c, err := sftp.NewClientPipe(cr, cw, sftp.UseConcurrentWrites(true), sftp.UseConcurrentReads(true))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cw.Close()
		sw.Close()
		c.Close()
	})
	return c
}

// A folder of many small files takes as long as its round trips, which
// go several at once: one after another, the 400 files here would take
// 400 times three round trips of 20 ms, 24 s, each way.
func TestFolderOverSlowLink(t *testing.T) {
	const files, rtt = 400, 20 * time.Millisecond
	c := slowTestClient(t, rtt)
	local, remote, back := t.TempDir(), t.TempDir(), t.TempDir()
	content := func(i int) []byte { return fmt.Appendf(nil, "file %d\n", i) }
	name := func(i int) string {
		return filepath.Join("tree", fmt.Sprintf("d%02d", i%20), "sub", fmt.Sprintf("f%04d.txt", i))
	}
	for i := range files {
		writeFile(t, filepath.Join(local, name(i)), content(i))
	}
	script := filepath.Join(local, "tree", "run.sh")
	writeFile(t, script, []byte("#!/bin/sh\n"))
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(local, "tree", "empty", "inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	limit := files * 3 * rtt / 4 // a quarter of one after another

	// Progress is told by one goroutine at a time: the race detector
	// sees it if not.
	var size, last, calls int64
	progress := func(n int64) {
		if n < last {
			t.Errorf("progress went back from %d to %d", last, n)
		}
		last = n
		calls++
	}
	start := time.Now()
	if err := Upload(context.Background(), c, filepath.Join(local, "tree"), remote, func(n int64) { size = n }, progress); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > limit {
		t.Errorf("upload took %v, over %v", took, limit)
	} else {
		t.Logf("upload of %d files took %v", files, took)
	}
	if last != size || calls < files {
		t.Errorf("upload progress ended at %d of %d after %d calls", last, size, calls)
	}

	var measured int64
	last, calls = 0, 0
	start = time.Now()
	if _, err := Download(context.Background(), c, filepath.Join(remote, "tree"), back, func(n int64) { measured = n }, progress); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > limit {
		t.Errorf("download took %v, over %v", took, limit)
	} else {
		t.Logf("download of %d files took %v", files, took)
	}
	if measured != size || last != size {
		t.Errorf("download measured %d and ended at %d of %d", measured, last, size)
	}

	for _, dir := range []string{remote, back} {
		for i := range files {
			if got, err := os.ReadFile(filepath.Join(dir, name(i))); err != nil || !bytes.Equal(got, content(i)) {
				t.Fatalf("%s: %q %v", filepath.Join(dir, name(i)), got, err)
			}
		}
		if fi, err := os.Stat(filepath.Join(dir, "tree", "empty", "inner")); err != nil || !fi.IsDir() {
			t.Errorf("%s: empty folder not copied: %v", dir, err)
		}
		if runtime.GOOS != "windows" {
			if fi, err := os.Stat(filepath.Join(dir, "tree", "run.sh")); err != nil || fi.Mode().Perm()&0o100 == 0 {
				t.Errorf("%s: script not runnable: %v", dir, err)
			}
		}
	}
}

// The first file that fails stops the others, and its error is the one
// reported, not theirs.
func TestFolderFirstError(t *testing.T) {
	c := newTestClient(t)
	local, remote, back := t.TempDir(), t.TempDir(), t.TempDir()
	for i := range 300 {
		writeFile(t, filepath.Join(remote, "tree", fmt.Sprintf("f%03d.bin", i)), randomBytes(40<<10))
	}
	// A folder where a file is to go.
	blocked := filepath.Join(back, "tree", "f150.bin")
	if err := os.MkdirAll(blocked, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := Download(context.Background(), c, filepath.Join(remote, "tree"), back, nil, nil)
	var pathErr *os.PathError
	if !errors.As(err, &pathErr) || pathErr.Path != blocked {
		t.Fatalf("download reported %v, want the error of %s", err, blocked)
	}
	// Nothing half written is left.
	left, _ := os.ReadDir(filepath.Join(back, "tree"))
	for _, e := range left {
		if fi, err := e.Info(); err == nil && !fi.IsDir() && fi.Size() != 40<<10 {
			t.Errorf("%s left with %d bytes", e.Name(), fi.Size())
		}
	}

	// An upload: a remote folder where a file is to go.
	writeFile(t, filepath.Join(local, "up", "a.txt"), []byte("a"))
	for i := range 300 {
		writeFile(t, filepath.Join(local, "up", fmt.Sprintf("f%03d.txt", i)), []byte("x"))
	}
	dst := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dst, "up", "f150.txt"), 0o755); err != nil {
		t.Fatal(err)
	}
	err = Upload(context.Background(), c, filepath.Join(local, "up"), dst, nil, nil)
	if err == nil || IsCanceled(err) {
		t.Fatalf("upload over a folder reported %v", err)
	}
}

func TestFolderCancel(t *testing.T) {
	c := newTestClient(t)
	local, remote, back := t.TempDir(), t.TempDir(), t.TempDir()
	for i := range 300 {
		writeFile(t, filepath.Join(local, "tree", fmt.Sprintf("f%03d.bin", i)), randomBytes(8<<10))
	}
	ctx, cancel := context.WithCancel(context.Background())
	err := Upload(ctx, c, filepath.Join(local, "tree"), remote, nil, func(n int64) {
		if n > 100<<10 {
			cancel()
		}
	})
	if !IsCanceled(err) {
		t.Fatalf("upload: %v, want canceled", err)
	}
	sent, _ := os.ReadDir(filepath.Join(remote, "tree"))
	if len(sent) == 0 || len(sent) > 200 {
		t.Errorf("%d files sent before and after the cancel", len(sent))
	}
	for _, e := range sent {
		if fi, err := e.Info(); err != nil || fi.Size() != 8<<10 {
			t.Errorf("part of %s left behind", e.Name())
		}
	}

	ctx, cancel = context.WithCancel(context.Background())
	_, err = Download(ctx, c, filepath.Join(local, "tree"), back, nil, func(n int64) {
		if n > 100<<10 {
			cancel()
		}
	})
	if !IsCanceled(err) {
		t.Fatalf("download: %v, want canceled", err)
	}
	got, _ := os.ReadDir(filepath.Join(back, "tree"))
	if len(got) == 0 || len(got) > 200 {
		t.Errorf("%d files fetched before and after the cancel", len(got))
	}
	// A canceled listing fetches nothing.
	ctx, cancel = context.WithCancel(context.Background())
	cancel()
	if _, err := Download(ctx, c, filepath.Join(local, "tree"), t.TempDir(), nil, nil); !IsCanceled(err) {
		t.Fatalf("download with a canceled context: %v", err)
	}
}

// A small file is read and written in one round trip by the size it was
// listed with: one that changed since goes the long way, whole.
func TestSmallFileChanged(t *testing.T) {
	c := newTestClient(t)
	dir, back := t.TempDir(), t.TempDir()
	cnt := func() *counter { return &counter{ctx: context.Background()} }
	for _, tc := range []struct {
		name          string
		listed, there int
	}{
		{"same", 100, 100},
		{"empty", 0, 0},
		{"grew", 100, 5000},
		{"grew past a packet", 100, 100 << 10},
		{"shrank", 5000, 100},
		{"emptied", 5000, 0},
		{"filled", 0, 5000},
		{"a packet", smallFile, smallFile},
		{"over a packet", smallFile + 1, smallFile + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(dir, "f")
			writeFile(t, p, randomBytes(tc.listed))
			listed, err := os.Stat(p)
			if err != nil {
				t.Fatal(err)
			}
			want := randomBytes(tc.there)
			writeFile(t, p, want)

			n := cnt()
			dst := filepath.Join(back, "down")
			if err := downloadFile(c, p, dst, listed, n, os.O_TRUNC); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(dst); !bytes.Equal(got, want) {
				t.Errorf("downloaded %d bytes, want %d", len(got), len(want))
			}
			if n.done != int64(len(want)) {
				t.Errorf("download counted %d of %d", n.done, len(want))
			}

			n = cnt()
			dst = filepath.Join(back, "up")
			if err := uploadFile(c, p, dst, listed, n); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(dst); !bytes.Equal(got, want) {
				t.Errorf("uploaded %d bytes, want %d", len(got), len(want))
			}
			if n.done != int64(len(want)) {
				t.Errorf("upload counted %d of %d", n.done, len(want))
			}
		})
	}
}

// A small file keeps its mode, set on the open file.
func TestSmallFileMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no modes")
	}
	c := newTestClient(t)
	local, remote := t.TempDir(), t.TempDir()
	for name, mode := range map[string]os.FileMode{"run.sh": 0o755, "secret": 0o600, "readonly": 0o444} {
		p := filepath.Join(local, name)
		writeFile(t, p, []byte(name))
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
		if err := Upload(context.Background(), c, p, remote, nil, nil); err != nil {
			t.Fatal(err)
		}
		fi, err := os.Stat(filepath.Join(remote, name))
		if err != nil || fi.Mode().Perm() != mode {
			t.Errorf("%s uploaded with mode %v, want %v (%v)", name, fi.Mode().Perm(), mode, err)
		}
	}
}

// Names that are one file where they go, as on a file system that
// ignores case, go one after another: the last replaces the others whole.
func TestAlike(t *testing.T) {
	names := []string{"a/Foo.txt", "a/bar", "a/foo.txt", "b/foo.txt", "a/FOO.TXT", "caf\u00e9", "cafe\u0301", "\u212a", "k"}
	groups := alike(names, func(s string) string { return s })
	want := [][]string{{"a/Foo.txt", "a/foo.txt", "a/FOO.TXT"}, {"a/bar"}, {"b/foo.txt"}, {"caf\u00e9", "cafe\u0301"}, {"\u212a", "k"}}
	if len(groups) != len(want) {
		t.Fatalf("groups %q, want %q", groups, want)
	}
	for i := range want {
		if !slices.Equal(groups[i], want[i]) {
			t.Errorf("group %d is %q, want %q", i, groups[i], want[i])
		}
	}

	// The files of a group never run at once, and run in order.
	var mu sync.Mutex
	running := map[string]bool{}
	var order []string
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	var files []string
	for i := range 200 {
		files = append(files, fmt.Sprintf("dir/File%d", i%20), fmt.Sprintf("dir/file%d", i%20))
	}
	err := eachFile(ctx, stop, files,
		func(s string) string { return s },
		func(string) int64 { return 0 },
		func(s string) error {
			key := strings.ToLower(s)
			mu.Lock()
			if running[key] {
				t.Errorf("%s runs while another of its name does", s)
			}
			running[key] = true
			if key == "dir/file7" {
				order = append(order, s)
			}
			mu.Unlock()
			time.Sleep(100 * time.Microsecond)
			mu.Lock()
			running[key] = false
			mu.Unlock()
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
	if len(order) != 20 || order[0] != "dir/File7" || order[19] != "dir/file7" {
		t.Errorf("order %q", order)
	}
}

// Large files, which go a few at a time, don't keep the small ones
// waiting, and a path that is not clean downloads as its clean one.
func TestLargeFilesBesideSmall(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	var sizes []int64
	for range 100 {
		sizes = append(sizes, largeFile)
	}
	for range 100 {
		sizes = append(sizes, 1)
	}
	release := make(chan struct{})
	var mu sync.Mutex
	small, large, most := 0, 0, 0
	err := eachFile(ctx, stop, sizes,
		func(n int64) string { return fmt.Sprint(rand.Int()) },
		func(n int64) int64 { return n },
		func(n int64) error {
			if n == 1 {
				mu.Lock()
				if small++; small == 100 {
					close(release) // every small one, while the large wait
				}
				mu.Unlock()
				return nil
			}
			mu.Lock()
			large++
			most = max(most, large)
			mu.Unlock()
			<-release
			mu.Lock()
			large--
			mu.Unlock()
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
	if most > largeWorkers {
		t.Errorf("%d large files at once, over %d", most, largeWorkers)
	}

	// The error of a large file is the one reported, not the stop it
	// gives the small ones.
	ctx, stop = context.WithCancel(context.Background())
	defer stop()
	boom := errors.New("boom")
	err = eachFile(ctx, stop, sizes,
		func(n int64) string { return fmt.Sprint(rand.Int()) },
		func(n int64) int64 { return n },
		func(n int64) error {
			if n == 1 {
				<-ctx.Done()
				return ctx.Err()
			}
			return boom
		})
	if err != boom {
		t.Errorf("reported %v, want the large file's error", err)
	}

	c := newTestClient(t)
	remote, back := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(remote, "d", "sub", "f.txt"), []byte("f"))
	if _, err := Download(context.Background(), c, remote+"//d/./", back, nil, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(back, "d", "sub", "f.txt")); string(got) != "f" {
		t.Errorf("downloaded %q", got)
	}
}
