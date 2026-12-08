package app

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"finallyshell/locales"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/pkg/sftp"
)

func TestPasteUploadFocus(t *testing.T) {
	a, p := testApp(t)
	s := demoSession(a, "files", "127.0.0.1")
	a.active = 0
	s.sftp = localSFTP(t)
	remote, local := t.TempDir(), t.TempDir()
	s.files.cwd, s.files.pathEdit, s.files.entries = remote, remote, nil

	conn := &keyConn{done: make(chan struct{})}
	defer close(conn.done)
	opts := a.terminalOptions(s.Host)
	opts.Conn = conn
	term, err := terminal.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	s.setTerm(term)

	report := filepath.Join(local, "report #1.txt")
	folder := filepath.Join(local, "photos")
	if err := os.WriteFile(report, []byte("report"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "a.txt"), []byte("photo"), 0o600); err != nil {
		t.Fatal(err)
	}

	tt := ui.NewTester(a.View, 1280, 820)
	p.tt = tt
	paste := func() { tt.Key(ui.Cmd, ui.KeyV) }
	box, ok := tt.Find(locales.ColName())
	if !ok {
		t.Fatal("file table is missing")
	}
	focusTable := func() { tt.ClickAt(box.X+40, box.Y+100) }

	files, err := transfer.FileData(report, folder)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := files.Read(transfer.FileList)
	if err != nil {
		t.Fatal(err)
	}
	var read bool
	offer := func(format transfer.Format, text string) {
		read = false
		tt.SetClipboardData(transfer.New(transfer.NewItem(
			transfer.Lazy(format, func() ([]byte, error) {
				read = true
				return payload, nil
			}),
			transfer.Bytes(transfer.Text, []byte(text)),
		)))
	}

	// A clipboard with both representations must follow the focused control.
	offer(transfer.FileList, "echo pasted")
	up, ok := tt.Find(locales.ParentFolder())
	if !ok {
		t.Fatal("parent folder button is missing")
	}
	// Click the path field in the toolbar above the left side of the table.
	tt.ClickAt(box.X+40, up.Y+up.H/2)
	tt.Key(ui.Cmd, ui.KeyA)
	paste()
	if read || s.files.pathEdit != "echo pasted" {
		t.Fatalf("path field pasted %q, file clipboard read: %v", s.files.pathEdit, read)
	}

	tt.ClickAt(760, 260)
	conn.sent(t, term)
	terminalPaste := a.shortcut(scPaste)
	tt.Key(terminalPaste.Mods, terminalPaste.Key)
	if got := conn.sent(t, term); read || got != "echo pasted" {
		t.Fatalf("terminal pasted %q, file clipboard read: %v", got, read)
	}
	if ui.Cmd == ui.Ctrl {
		paste()
		if got := conn.sent(t, term); read || got != "\x16" {
			t.Fatalf("terminal sent %q for Ctrl+V, file clipboard read: %v", got, read)
		}
	}

	focusTable() // the empty body is focusable even with no selected row
	tt.SetClipboard(report)
	paste()
	offer(transfer.FileList, "echo pasted")
	tt.KeyRepeat(ui.Cmd, ui.KeyV)
	if read {
		t.Fatal("key repeat read the file clipboard")
	}
	paste()
	p.until(t, "pasted uploads", func() bool { return len(a.transfers.jobs) == 2 && a.transfers.active() == 0 })
	for name, want := range map[string]string{"report #1.txt": "report", "photos/a.txt": "photo"} {
		if got, err := os.ReadFile(filepath.Join(remote, name)); err != nil || string(got) != want {
			t.Fatalf("uploaded %s: %q, %v", name, got, err)
		}
	}
	p.until(t, "refreshed listing", func() bool { return !s.files.loading && len(s.files.entries) == 2 })

	// URI lists also work. On macOS the native Edit menu routes Cmd+V
	// through an edit command, so exercise that path as well as key events.
	offer(transfer.URIList, "")
	if runtime.GOOS == "darwin" {
		tt.Command("paste")
	} else {
		paste()
	}
	p.until(t, "replace confirmation", func() bool { return a.replace != nil })
	question := a.replace
	offer(transfer.FileList, "")
	paste()
	if read || a.replace != question {
		t.Fatal("paste escaped the replace dialog")
	}
	tt.Key(0, ui.KeyEscape)
	if a.replace != nil {
		t.Fatal("replace dialog did not close")
	}
	paste()
	p.until(t, "replace confirmation after focus returns", func() bool { return a.replace != nil })
	tt.Key(0, ui.KeyEscape)
	offer(transfer.FileList, "")
	tt.RightClickAt(box.X+40, box.Y+100)
	if read {
		t.Fatal("opening the context menu read the file clipboard")
	}
	if err := tt.ChooseMenuItem(locales.RightClickPaste()); err != nil {
		t.Fatal(err)
	}
	p.until(t, "replace confirmation after choosing Paste", func() bool { return a.replace != nil })
}

func TestClipboardPasteRetainsFilesUntilReplaceFinishes(t *testing.T) {
	for _, action := range []string{"replace", "cancel"} {
		t.Run(action, func(t *testing.T) {
			a, p, tt, s, remote := newSearchFixture(t)
			a.copyRemoteFiles(s, []string{"alpha.txt", "src"})
			p.until(t, "initial copy", a.transfers.jobs[0].finished)
			staged := a.transfers.clipboardDir
			assertClipboardFiles(t, tt, filepath.Join(staged, "alpha.txt"), filepath.Join(staged, "src"))
			alpha := filepath.Join(remote, "alpha.txt")
			main := filepath.Join(remote, "src", "main.go")
			for _, file := range []string{alpha, main} {
				if err := os.WriteFile(file, []byte("changed"), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			tableMenu(t, tt, "alpha.txt")
			if err := tt.ChooseMenuItem(locales.RightClickPaste()); err != nil {
				t.Fatal(err)
			}
			p.until(t, "replace question", func() bool { return a.replace != nil })
			a.copyRemoteFiles(s, []string{"beta.conf"})
			p.until(t, "new copy", a.transfers.jobs[1].finished)
			a.transfers.clipboardIO.Wait()
			if a.transfers.clipboardDir == staged {
				t.Fatal("the new copy failed to publish")
			}
			if _, err := os.Stat(staged); err != nil {
				t.Fatalf("the pending paste lost its files: %v", err)
			}

			button := locales.Cancel()
			if action == "replace" {
				button = locales.Replace()
			}
			if err := tt.Click(button); err != nil {
				t.Fatal(err)
			}
			want := map[string]string{alpha: "changed", main: "changed"}
			if action == "replace" {
				p.until(t, "both pasted uploads", func() bool { return len(a.transfers.jobs) == 4 && a.transfers.active() == 0 })
				for _, job := range a.transfers.jobs[2:] {
					if job.state != transferDone {
						t.Fatalf("paste %s: state %v, error %v", job.name(), job.state, job.err)
					}
				}
				want[alpha], want[main] = strings.Repeat("a", 300), "package main\n"
			}
			a.transfers.clipboardIO.Wait()
			assertClipboardDirRemoved(t, staged)
			for file, content := range want {
				if got, err := os.ReadFile(file); err != nil || string(got) != content {
					t.Errorf("%s: got %q, %v", file, got, err)
				}
			}
		})
	}
}

func TestClipboardPasteKeepsUploadingAfterNewCopy(t *testing.T) {
	a, p, tt, source, remote := newSearchFixture(t)
	if err := os.WriteFile(filepath.Join(remote, "src", "second.txt"), []byte("second"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.copyRemoteFiles(source, []string{"src"})
	p.until(t, "initial copy", a.transfers.jobs[0].finished)
	staged := a.transfers.clipboardDir
	files, err := tt.ClipboardData().Files()
	if err != nil || len(files) != 1 {
		t.Fatalf("clipboard paths %v: %v", files, err)
	}

	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	started, resume := make(chan struct{}), make(chan struct{})
	resumeUpload := sync.OnceFunc(func() { close(resume) })
	defer resumeUpload()
	handlers := sftp.InMemHandler()
	handlers.FilePut = pausedSFTPWriter{handlers.FilePut, started, resume}
	go sftp.NewRequestServer(server, handlers).Serve()
	target := demoSession(a, "paste", "127.0.0.1")
	target.sftp, err = sftp.NewClientPipe(client, client)
	if err != nil {
		t.Fatal(err)
	}
	a.upload(target, files, "/")
	p.until(t, "running upload", func() bool { return len(a.transfers.jobs) == 2 && a.transfers.jobs[1].state == transferRunning })
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the upload did not reach its first file")
	}

	a.copyRemoteFiles(source, []string{"beta.conf"})
	p.until(t, "new copy during upload", a.transfers.jobs[2].finished)
	if a.transfers.clipboardDir == staged || a.transfers.clipboardRefs[staged] == 0 {
		t.Fatal("publishing the new copy must leave the upload's staging directory held")
	}
	resumeUpload()
	job := a.transfers.jobs[1]
	p.until(t, "folder upload", job.finished)
	if job.state != transferDone {
		t.Fatalf("folder upload: state %v, error %v", job.state, job.err)
	}
	a.transfers.clipboardIO.Wait()
	assertClipboardDirRemoved(t, staged)
	for name, want := range map[string]string{"/src/main.go": "package main\n", "/src/second.txt": "second"} {
		file, err := target.sftp.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(file)
		file.Close()
		if err != nil || string(got) != want {
			t.Errorf("%s: got %q, %v", name, got, err)
		}
	}
}

type pausedSFTPWriter struct {
	sftp.FileWriter
	started chan<- struct{}
	resume  <-chan struct{}
}

func (w pausedSFTPWriter) Filewrite(req *sftp.Request) (io.WriterAt, error) {
	if req.Filepath == "/src/main.go" {
		close(w.started)
		<-w.resume
	}
	return w.FileWriter.Filewrite(req)
}
