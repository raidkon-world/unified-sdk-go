package exec

import "testing"

type captureHook struct {
	prepared bool
	dispatched bool
}

func (this *captureHook) PrepareCommand(spec ExecuteSpec, option Option) ExecuteRegisterResult {
	this.prepared = true
	return InterceptedRegisterResult(ExecuteResponse{ExitCode: 42, Mode: option.Mode})
}

func (this *captureHook) DispatchedCommand(spec ExecuteSpec, option Option, pipes *ProcessPipes) {
	this.dispatched = true
}

func TestExecuteRegistryIntercept(t *testing.T) {
	hook := &captureHook{}
	reg := NewRegistry(hook)
	res := reg.PrepareCommand(ExecuteSpec{Shell: "echo"}, Option{Mode: ExecuteModeShell})
	if !res.Captured || res.Response == nil || res.Response.ExitCode != 42 {
		t.Fatalf("intercept mismatch: %+v", res)
	}
	if !hook.prepared {
		t.Fatal("hook prepare not called")
	}
	reg.DispatchedCommand(ExecuteSpec{}, Option{}, &ProcessPipes{})
	if !hook.dispatched {
		t.Fatal("hook dispatch not called")
	}
}

func TestExecuteRegistryChainAndDefaults(t *testing.T) {
	if PassRegisterResult().Captured || WithRegisterResult(nil, nil).Spec != nil {
		t.Fatal("register result helpers mismatch")
	}
	reg := NewRegistry()
	if reg == nil {
		t.Fatal("new registry nil")
	}
	pass := &passThroughHook{}
	reg.Register(pass)
	res := reg.PrepareCommand(ExecuteSpec{Argv: []string{"x"}}, Option{Mode: ExecuteModeDirect})
	if res.Captured || res.Spec == nil || res.Spec.Argv[0] != "x" {
		t.Fatalf("chain prepare mismatch: %+v", res)
	}
	if DefaultRegistry() == nil {
		t.Fatal("default registry nil")
	}
}

type passThroughHook struct{}

func (this *passThroughHook) PrepareCommand(spec ExecuteSpec, option Option) ExecuteRegisterResult {
	return WithRegisterResult(&spec, &option)
}
func (this *passThroughHook) DispatchedCommand(spec ExecuteSpec, option Option, pipes *ProcessPipes) {}

func TestExecuteUsesRegistry(t *testing.T) {
	old := defaultExecuteRegistry
	defer func() { defaultExecuteRegistry = old }()
	hook := &captureHook{}
	defaultExecuteRegistry = NewRegistry(hook)
	resp := Of((ExecuteSpecCompiler{}).FromString("echo"), nil).Execute()
	if resp.ExitCode != 42 {
		t.Fatalf("registry intercept execute mismatch: %+v", resp)
	}
}
