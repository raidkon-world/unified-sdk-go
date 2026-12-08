package exec

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/raidkon-world/unified-sdk-go/stream"
)

type fakeStream struct {
	writes int
	closed bool
}

func (this *fakeStream) Close()                 { this.closed = true }
func (this *fakeStream) IsClosed() bool         { return this.closed }
func (this *fakeStream) GetURI() string         { return "fake://" }
func (this *fakeStream) Read(length int) []byte { _ = length; return nil }
func (this *fakeStream) Write(data []byte) int  { this.writes += len(data); return len(data) }
func (this *fakeStream) EOF() bool              { return false }
func (this *fakeStream) Flush()                 {}
func (this *fakeStream) Seek(offset int64, whence stream.SeekWhence) int64 {
	_ = offset
	_ = whence
	return 0
}
func (this *fakeStream) Tell() int64                                  { return 0 }
func (this *fakeStream) GetStat() *stream.StatInfo                    { return nil }
func (this *fakeStream) IsReadable() bool                             { return true }
func (this *fakeStream) IsWritable() bool                             { return true }
func (this *fakeStream) IsSeekable() bool                             { return false }
func (this *fakeStream) IsBinary() bool                               { return true }
func (this *fakeStream) IsTimedOut() bool                             { return false }
func (this *fakeStream) IsBlocking() bool                             { return true }
func (this *fakeStream) GetUnreadBytes() int                          { return 0 }
func (this *fakeStream) IsReadableForSelect() bool                    { return true }
func (this *fakeStream) IsWritableForSelect() bool                    { return true }
func (this *fakeStream) IsExceptForSelect() bool                      { return false }
func (this *fakeStream) SetBlocking(blocking bool)                    { _ = blocking }
func (this *fakeStream) SetReadTimeout(seconds int, microseconds int) { _, _ = seconds, microseconds }
func (this *fakeStream) SetChunkSize(size int)                        { _ = size }
func (this *fakeStream) SetReadBuffer(size int)                       { _ = size }
func (this *fakeStream) SetWriteBuffer(size int)                      { _ = size }
func (this *fakeStream) GetReadTimeoutSeconds() int                   { return 0 }
func (this *fakeStream) GetReadTimeoutMicroseconds() int              { return 0 }
func (this *fakeStream) GetChunkSize() int                            { return 0 }
func (this *fakeStream) GetReadBuffer() int                           { return 0 }
func (this *fakeStream) GetWriteBuffer() int                          { return 0 }
func (this *fakeStream) SupportsLock() bool                           { return false }
func (this *fakeStream) Lock(operation stream.LockOperation) bool     { _ = operation; return false }
func (this *fakeStream) Unlock() bool                                 { return false }
func (this *fakeStream) IsTty() bool                                  { return false }
func (this *fakeStream) IsLocal() bool                                { return true }

func TestOptionDefaultsAndCompiler(t *testing.T) {
	d := (*Option)(nil).withDefaults()
	if d.Mode != ExecuteModeShell || !d.CaptureStdout || !d.Wait {
		t.Fatalf("nil defaults mismatch: %+v", d)
	}
	o := (&Option{}).withDefaults()
	if o.Mode != ExecuteModeShell || !o.CaptureStdout || o.Wait || !o.ControlExecute {
		t.Fatalf("empty defaults mismatch: %+v", o)
	}
	o2 := (&Option{Wait: false}).withDefaults()
	if !o2.ControlExecute || o2.Wait {
		t.Fatalf("wait=false defaults mismatch: %+v", o2)
	}
	o3 := (&Option{Wait: false, ControlExecute: true}).withDefaults()
	if o3.Wait {
		t.Fatalf("control execute mismatch: %+v", o3)
	}

	spec := (ExecuteSpecCompiler{}).FromString("echo a | cat && true")
	if !spec.IsPipeline || !spec.IsCompound || spec.Shell == "" {
		t.Fatalf("spec from string mismatch: %+v", spec)
	}
	spec2 := (ExecuteSpecCompiler{}).FromArgv([]string{"echo", "x"})
	if spec2.Raw != "echo x" || len(spec2.Argv) != 2 {
		t.Fatalf("spec from argv mismatch: %+v", spec2)
	}
}

func TestProcessPipesAndHandleMethods(t *testing.T) {
	pipes := &ProcessPipes{}
	fs := &fakeStream{}
	pipes.SetStdin(fs)
	pipes.SetStdout(fs)
	pipes.SetStderr(fs)
	if pipes.GetStdin() != fs || pipes.GetStdout() != fs || pipes.GetStderr() != fs {
		t.Fatal("pipes get* mismatch")
	}
	if !pipes.HasStdin() || !pipes.HasStdout() || !pipes.HasStderr() {
		t.Fatal("pipes has* mismatch")
	}
	if pipes.GetPrimaryStream() != fs {
		t.Fatal("primary stream should prefer stdout")
	}
	pipes.SetStdout(nil)
	if pipes.GetPrimaryStream() != fs {
		t.Fatal("primary stream should fallback to stdin")
	}

	p := &ExecuteProcess{}
	var wrote int
	if pipes := p.GetPipes(); pipes != nil {
		if stdin := pipes.GetStdin(); stdin != nil {
			wrote = stdin.Write([]byte("x"))
		}
	}
	if p.GetHandle().IsValid() || p.GetHandle().GetRegistryKey() != 0 || p.GetPrimaryStream() != nil || wrote != 0 || p.Kill(0) {
		t.Fatal("empty process methods mismatch")
	}
	if p.Close() != 1 {
		t.Fatal("close empty process mismatch")
	}

	p2 := &ExecuteProcess{pipes: pipes, status: ProcessStatus{State: ProcessStateRunning, Pid: 5}}
	var wrote2 int
	if stdin := p2.GetPipes().GetStdin(); stdin != nil {
		wrote2 = stdin.Write([]byte("abc"))
	}
	if !p2.IsRunning() || p2.GetStatus().Pid != 5 || wrote2 != 3 {
		t.Fatal("process state/write mismatch")
	}
	if p2.GetPipes() == nil {
		t.Fatal("get pipes mismatch")
	}
	p2.pipes.stdin = nil
	p2.pipes.stdout = fs
	p2.pipes.stderr = fs
	if p2.GetPrimaryStream() != fs {
		t.Fatal("process primary stream mismatch")
	}
}

func TestExecuteRunModesAndResponses(t *testing.T) {
	e := New(nil)
	if e.GetSpec() != nil || e.GetLastResponse() != nil || e.GetProcess() != nil {
		t.Fatal("new execute getters mismatch")
	}
	r := e.Execute()
	if r.ExitCode != 1 || r.Mode != ExecuteModeShell {
		t.Fatalf("execute nil spec mismatch: %+v", r)
	}

	spec := (ExecuteSpecCompiler{}).FromString("echo hello")
	e.SetSpec(spec)
	r = e.Execute()
	if !r.IsSuccess() || r.GetExitCode() != 0 || r.GetStdout() == "" || r.GetMode() != ExecuteModeShell || r.HasProcessControl() {
		t.Fatalf("shell run mismatch: %+v", r)
	}
	if r.GetStdout() == "" || r.GetProcess() != nil {
		t.Fatal("response accessors mismatch")
	}
	if e.GetLastResponse() == nil || e.GetProcess() != nil {
		t.Fatal("execute tracked response mismatch")
	}

	specDirect := (ExecuteSpecCompiler{}).FromArgv([]string{"sh", "-c", "echo $SDK_EXEC_ENV"})
	r = Run(specDirect, &Option{Mode: ExecuteModeDirect, Env: map[string]string{"SDK_EXEC_ENV": "ok"}, Wait: true})
	if !r.IsSuccess() || strings.Split(r.GetStdout(), "\n")[0] != "ok" {
		t.Fatalf("direct run/env mismatch: %+v", r)
	}

	// Non-zero exit and stderr capture.
	r = Run((ExecuteSpecCompiler{}).FromString("sh -c 'echo err1 1>&2; exit 7'"), &Option{CaptureStdout: true, CaptureStderr: true, Wait: true})
	if r.GetExitCode() != 7 || r.GetStderr() == "" || r.IsSuccess() {
		t.Fatalf("non-zero mismatch: %+v", r)
	}
	if strings.Split(r.GetStdout(), "\n")[0] != "" {
		t.Fatal("stdout lines on empty stdout mismatch")
	}
}

func TestExecuteControlTimeoutAndProcessMethods(t *testing.T) {
	// cmd.Start error path
	bad := Of((ExecuteSpecCompiler{}).FromArgv([]string{"/definitely/not-found-cmd"}), &Option{
		Mode:           ExecuteModeDirect,
		ControlExecute: true,
		Wait:           false,
	})
	if r := bad.Execute(); r.ExitCode != 1 || r.Process != nil {
		t.Fatalf("start error mismatch: %+v", r)
	}

	// Control process, stdin pipe, kill and close.
	execCtl := Of((ExecuteSpecCompiler{}).FromString("sleep 2"), &Option{
		ControlExecute: true,
		Wait:           false,
		StdinPipe:      true,
	})
	resp := execCtl.Execute()
	if !resp.IsSuccess() || !resp.HasProcessControl() || resp.Process == nil {
		t.Fatalf("control execute mismatch: %+v", resp)
	}
	pr := resp.Process
	if !pr.GetHandle().IsValid() || pr.GetHandle().GetRegistryKey() == 0 {
		t.Fatal("process handle mismatch")
	}
	if stdin := pr.GetPipes().GetStdin(); stdin != nil {
		_ = stdin.Write([]byte("x"))
	}
	if !pr.Kill(0) {
		t.Fatal("kill with default signal failed")
	}
	_ = pr.Close()
	if pr.GetStatus().State != ProcessStateExited {
		t.Fatal("close should mark state exited")
	}

	// Timeout path.
	timeout := 1
	r := Run((ExecuteSpecCompiler{}).FromString("sleep 2"), &Option{
		TimeoutSeconds: &timeout,
		CaptureStdout:  true,
		CaptureStderr:  true,
		Wait:           true,
	})
	if r.GetExitCode() != 1 {
		t.Fatalf("timeout mismatch: %+v", r)
	}

	// Cwd usage.
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/x.txt", []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	r = Run((ExecuteSpecCompiler{}).FromString("pwd"), &Option{Cwd: dir, CaptureStdout: true, Wait: true})
	if !stringsHasPrefixTrimmed(r.GetStdout(), dir) {
		t.Fatalf("cwd mismatch: %q", r.GetStdout())
	}
}

func TestHelperFunctionsAndStatuses(t *testing.T) {
	if timeSecond(2) != 2*time.Second {
		t.Fatal("timeSecond mismatch")
	}
	if !(ProcessStatus{State: ProcessStateRunning}.IsRunning()) {
		t.Fatal("status is running mismatch")
	}
	if (ProcessStatus{State: ProcessStateExited}.IsRunning()) {
		t.Fatal("status exited mismatch")
	}

	if !SetHostPriority(SchedulerPriorityNormal) {
		// On restricted environments, EPERM may happen for non-zero priorities.
		// Normal priority should still be accepted on Linux.
		t.Fatal("set host priority normal failed")
	}
}

func TestWithAndOfHelpers(t *testing.T) {
	o := &Option{CaptureStdout: true}
	e := With(o)
	if e == nil {
		t.Fatal("with returned nil")
	}
	spec := (ExecuteSpecCompiler{}).FromString("echo helper")
	e2 := Of(spec, o)
	if e2.GetSpec() == nil {
		t.Fatal("of helper should set spec")
	}
}

func TestExecuteNonExitErrorAndCloseStdin(t *testing.T) {
	r := Run((ExecuteSpecCompiler{}).FromArgv([]string{"/definitely/not-found-cmd-xyz"}), &Option{
		Mode: ExecuteModeDirect,
		Wait: true,
	})
	if r.GetExitCode() != 1 || r.IsSuccess() {
		t.Fatalf("non-exit exec error mismatch: %+v", r)
	}

	execCtl := Of((ExecuteSpecCompiler{}).FromArgv([]string{"sh", "-c", "read x"}), &Option{
		ControlExecute: true,
		Wait:           false,
		StdinPipe:      true,
		CaptureStdout:  false,
		CaptureStderr:  false,
	})
	resp := execCtl.Execute()
	if resp.Process == nil {
		t.Fatal("expected process with stdin pipe")
	}
	if stdin := resp.Process.GetPipes().GetStdin(); stdin != nil {
		_ = stdin.Write([]byte("x\n"))
	}
	code := resp.Process.Close()
	if code < 0 {
		t.Fatalf("unexpected close code: %d", code)
	}
}

func stringsHasPrefixTrimmed(s, prefix string) bool {
	s = trimLine(s)
	return len(s) >= len(prefix) && s[:len(prefix)] == prefix
}

func trimLine(s string) string {
	for len(s) > 0 && (s[len(s)-1] == '\n' || s[len(s)-1] == '\r') {
		s = s[:len(s)-1]
	}
	return s
}
