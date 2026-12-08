package exec

import (
	"bytes"
	"context"
	"io"
	"os"
	osexec "os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/raidkon-world/unified-sdk-go/stream"
)

type ExecuteMode int

const (
	ExecuteModeShell  ExecuteMode = 1
	ExecuteModeDirect ExecuteMode = 2
)

type ProcessState int

const (
	ProcessStateUnknown  ProcessState = 0
	ProcessStateRunning  ProcessState = 1
	ProcessStateStopped  ProcessState = 2
	ProcessStateSignaled ProcessState = 3
	ProcessStateExited   ProcessState = 4
)

type SchedulerPriority int

const (
	SchedulerPriorityLowest  SchedulerPriority = -2
	SchedulerPriorityLow     SchedulerPriority = -1
	SchedulerPriorityNormal  SchedulerPriority = 0
	SchedulerPriorityHigh    SchedulerPriority = 1
	SchedulerPriorityHighest SchedulerPriority = 2
)

type Option struct {
	Mode                ExecuteMode
	StdoutPrint         bool
	StderrPrint         bool
	CaptureStdout       bool
	CaptureStderr       bool
	ControlExecute      bool
	StdinPipe           bool
	Wait                bool
	MergeStderrToStdout bool
	Cwd                 string
	Env                 map[string]string
	TimeoutSeconds      *int
	Priority            *SchedulerPriority
}

func (this *Option) withDefaults() Option {
	if this == nil {
		return Option{
			Mode:          ExecuteModeShell,
			CaptureStdout: true,
			Wait:          true,
		}
	}
	cp := *this
	if cp.Mode == 0 {
		cp.Mode = ExecuteModeShell
	}
	if !cp.CaptureStdout && !cp.CaptureStderr && !cp.StdoutPrint && !cp.StderrPrint {
		cp.CaptureStdout = true
	}
	if !cp.Wait && !cp.ControlExecute {
		cp.ControlExecute = true
	}
	if !cp.Wait && cp.ControlExecute {
		return cp
	}
	cp.Wait = true
	return cp
}

type ExecuteSpec struct {
	Raw        string
	Argv       []string
	Shell      string
	IsPipeline bool
	IsCompound bool
}

type ExecuteSpecCompiler struct{}

func (this ExecuteSpecCompiler) FromString(raw string) ExecuteSpec {
	return ExecuteSpec{
		Raw:        raw,
		Shell:      raw,
		IsPipeline: strings.Contains(raw, "|"),
		IsCompound: strings.Contains(raw, "&&") || strings.Contains(raw, "||") || strings.Contains(raw, ";"),
	}
}

func (this ExecuteSpecCompiler) FromArgv(argv []string) ExecuteSpec {
	raw := strings.Join(argv, " ")
	return ExecuteSpec{Raw: raw, Argv: append([]string{}, argv...), Shell: raw}
}

type ProcessHandle struct {
	valid       bool
	registryKey int64
}

func (this ProcessHandle) IsValid() bool         { return this.valid }
func (this ProcessHandle) GetRegistryKey() int64 { return this.registryKey }

type ProcessStatus struct {
	State      ProcessState
	Pid        int
	ExitCode   int
	TermSignal int
	StopSignal int
	Command    string
}

func (this ProcessStatus) IsRunning() bool { return this.State == ProcessStateRunning }

type ProcessPipes struct {
	stdin  stream.Interface
	stdout stream.Interface
	stderr stream.Interface
}

func (this *ProcessPipes) SetStdin(s stream.Interface)  { this.stdin = s }
func (this *ProcessPipes) SetStdout(s stream.Interface) { this.stdout = s }
func (this *ProcessPipes) SetStderr(s stream.Interface) { this.stderr = s }
func (this *ProcessPipes) GetStdin() stream.Interface   { return this.stdin }
func (this *ProcessPipes) GetStdout() stream.Interface  { return this.stdout }
func (this *ProcessPipes) GetStderr() stream.Interface  { return this.stderr }
func (this *ProcessPipes) HasStdin() bool               { return this.stdin != nil }
func (this *ProcessPipes) HasStdout() bool              { return this.stdout != nil }
func (this *ProcessPipes) HasStderr() bool              { return this.stderr != nil }
func (this *ProcessPipes) GetPrimaryStream() stream.Interface {
	if this.stdout != nil {
		return this.stdout
	}
	return this.stdin
}

type ExecuteProcess struct {
	mu     sync.Mutex
	cmd    *osexec.Cmd
	pipes  *ProcessPipes
	status ProcessStatus
}

func (this *ExecuteProcess) GetHandle() ProcessHandle {
	return ProcessHandle{valid: this.cmd != nil, registryKey: int64(this.status.Pid)}
}
func (this *ExecuteProcess) GetPipes() *ProcessPipes { return this.pipes }
func (this *ExecuteProcess) GetPrimaryStream() stream.Interface {
	if this.pipes == nil {
		return nil
	}
	return this.pipes.GetPrimaryStream()
}
func (this *ExecuteProcess) IsRunning() bool {
	this.mu.Lock()
	defer this.mu.Unlock()
	return this.status.State == ProcessStateRunning
}
func (this *ExecuteProcess) GetStatus() ProcessStatus {
	this.mu.Lock()
	defer this.mu.Unlock()
	return this.status
}
func (this *ExecuteProcess) Kill(signal int) bool {
	if this.cmd == nil || this.cmd.Process == nil {
		return false
	}
	if signal == 0 {
		signal = int(syscall.SIGTERM)
	}
	return this.cmd.Process.Signal(syscall.Signal(signal)) == nil
}
func (this *ExecuteProcess) Close() int {
	if this.pipes != nil {
		if this.pipes.stdin != nil {
			this.pipes.stdin.Close()
		}
	}
	if this.cmd == nil {
		return 1
	}
	_ = this.cmd.Wait()
	this.mu.Lock()
	defer this.mu.Unlock()
	if this.cmd.ProcessState != nil {
		this.status.ExitCode = this.cmd.ProcessState.ExitCode()
		this.status.State = ProcessStateExited
		return this.status.ExitCode
	}
	return 1
}

type ExecuteResponse struct {
	ExitCode int
	Stdout   string
	Stderr   string
	Process  *ExecuteProcess
	Mode     ExecuteMode
}

func (this ExecuteResponse) GetExitCode() int  { return this.ExitCode }
func (this ExecuteResponse) GetStdout() string { return this.Stdout }
func (this ExecuteResponse) GetStderr() string { return this.Stderr }
func (this ExecuteResponse) GetProcess() *ExecuteProcess { return this.Process }
func (this ExecuteResponse) GetMode() ExecuteMode        { return this.Mode }
func (this ExecuteResponse) IsSuccess() bool             { return this.ExitCode == 0 }
func (this ExecuteResponse) HasProcessControl() bool     { return this.Process != nil }

type Execute struct {
	option       Option
	spec         *ExecuteSpec
	lastResponse *ExecuteResponse
	process      *ExecuteProcess
}

func New(option *Option) *Execute {
	o := (*Option)(nil).withDefaults()
	if option != nil {
		o = option.withDefaults()
	}
	return &Execute{option: o}
}

func Of(spec ExecuteSpec, option *Option) *Execute {
	e := New(option)
	e.spec = &spec
	return e
}

func With(option *Option) *Execute { return New(option) }
func Run(spec ExecuteSpec, option *Option) ExecuteResponse {
	return Of(spec, option).Execute()
}

func SetHostPriority(priority SchedulerPriority) bool {
	return syscall.Setpriority(syscall.PRIO_PROCESS, 0, int(priority)) == nil
}

func (this *Execute) SetSpec(spec ExecuteSpec) *Execute { this.spec = &spec; return this }
func (this *Execute) GetSpec() *ExecuteSpec             { return this.spec }
func (this *Execute) GetLastResponse() *ExecuteResponse { return this.lastResponse }
func (this *Execute) GetProcess() *ExecuteProcess       { return this.process }

func (this *Execute) Execute() ExecuteResponse {
	if this.spec == nil {
		return ExecuteResponse{ExitCode: 1, Mode: this.option.Mode}
	}
	prep := defaultExecuteRegistry.PrepareCommand(*this.spec, this.option)
	if prep.Captured && prep.Response != nil {
		this.lastResponse = prep.Response
		this.process = prep.Response.Process
		return *prep.Response
	}
	spec := *this.spec
	opt := this.option
	if prep.Spec != nil {
		spec = *prep.Spec
	}
	if prep.Option != nil {
		opt = *prep.Option
	}
	resp := runSpec(spec, opt)
	if resp.Process != nil && resp.Process.GetPipes() != nil {
		defaultExecuteRegistry.DispatchedCommand(spec, opt, resp.Process.GetPipes())
	}
	this.lastResponse = &resp
	this.process = resp.Process
	return resp
}

func runSpec(spec ExecuteSpec, option Option) ExecuteResponse {
	var cmd *osexec.Cmd
	if option.Mode == ExecuteModeDirect && len(spec.Argv) > 0 {
		cmd = osexec.Command(spec.Argv[0], spec.Argv[1:]...)
	} else {
		cmd = osexec.Command("/bin/sh", "-c", spec.Shell)
	}
	cmd.Dir = option.Cwd
	if option.Env != nil {
		env := os.Environ()
		for k, v := range option.Env {
			env = append(env, k+"="+v)
		}
		cmd.Env = env
	}
	var stdoutBuf, stderrBuf bytes.Buffer
	if option.CaptureStdout {
		cmd.Stdout = &stdoutBuf
	}
	if option.CaptureStderr {
		cmd.Stderr = &stderrBuf
	}
	process := &ExecuteProcess{
		cmd:    cmd,
		status: ProcessStatus{State: ProcessStateRunning, Command: spec.Raw},
		pipes:  &ProcessPipes{},
	}
	if option.StdinPipe {
		in, _ := cmd.StdinPipe()
		process.pipes.stdin = stream.FromReadWriteCloser(structReadWriteCloser{Writer: in}, "exec://stdin")
	}
	if option.ControlExecute && !option.Wait {
		if err := cmd.Start(); err != nil {
			return ExecuteResponse{ExitCode: 1, Mode: option.Mode}
		}
		process.status.Pid = cmd.Process.Pid
		return ExecuteResponse{ExitCode: 0, Process: process, Mode: option.Mode}
	}
	ctx := context.Background()
	if option.TimeoutSeconds != nil && *option.TimeoutSeconds > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), timeSecond(*option.TimeoutSeconds))
		defer cancel()
	}
	done := make(chan error, 1)
	// Start синхронно: он выставляет cmd.Process, а ветка таймаута ниже
	// читает cmd.Process для Kill. Если запускать cmd.Run() целиком в
	// горутине, чтение и запись cmd.Process идут одновременно — data race
	// (ловится go test -race). Wait уводим в горутину, он безопасен.
	if err := cmd.Start(); err != nil {
		return ExecuteResponse{ExitCode: 1, Mode: option.Mode}
	}
	go func() { done <- cmd.Wait() }()
	select {
	case <-ctx.Done():
		_ = cmd.Process.Kill()
		// Дождаться Wait: иначе буферы stdout/stderr читаются, пока
		// os/exec ещё пишет в них из горутины копирования — data race
		// на bytes.Buffer (ловится go test -race).
		<-done
		return ExecuteResponse{ExitCode: 1, Stdout: stdoutBuf.String(), Stderr: stderrBuf.String(), Mode: option.Mode}
	case err := <-done:
		exitCode := 0
		if err != nil {
			if ee, ok := err.(*osexec.ExitError); ok {
				exitCode = ee.ExitCode()
			} else {
				exitCode = 1
			}
		}
		return ExecuteResponse{ExitCode: exitCode, Stdout: stdoutBuf.String(), Stderr: stderrBuf.String(), Mode: option.Mode}
	}
}

type structReadWriteCloser struct {
	io.Reader
	io.Writer
}

func (this structReadWriteCloser) Close() error { return nil }

func timeSecond(sec int) (d time.Duration) { return time.Duration(sec) * time.Second }
