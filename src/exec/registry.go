package exec

type ExecuteRegisterResult struct {
	Captured bool
	Spec     *ExecuteSpec
	Option   *Option
	Response *ExecuteResponse
}

func PassRegisterResult() ExecuteRegisterResult {
	return ExecuteRegisterResult{}
}

func WithRegisterResult(spec *ExecuteSpec, option *Option) ExecuteRegisterResult {
	return ExecuteRegisterResult{Spec: spec, Option: option}
}

func InterceptedRegisterResult(response ExecuteResponse) ExecuteRegisterResult {
	return ExecuteRegisterResult{Captured: true, Response: &response}
}

type ExecuteRegistry interface {
	PrepareCommand(spec ExecuteSpec, option Option) ExecuteRegisterResult
	DispatchedCommand(spec ExecuteSpec, option Option, pipes *ProcessPipes)
}

type Registry struct {
	hooks []ExecuteRegistry
}

func NewRegistry(hooks ...ExecuteRegistry) *Registry {
	return &Registry{hooks: append([]ExecuteRegistry{}, hooks...)}
}

func (this *Registry) Register(hook ExecuteRegistry) {
	this.hooks = append(this.hooks, hook)
}

func (this *Registry) PrepareCommand(spec ExecuteSpec, option Option) ExecuteRegisterResult {
	curSpec := spec
	curOpt := option
	for _, hook := range this.hooks {
		res := hook.PrepareCommand(curSpec, curOpt)
		if res.Captured {
			return res
		}
		if res.Spec != nil {
			curSpec = *res.Spec
		}
		if res.Option != nil {
			curOpt = *res.Option
		}
	}
	return WithRegisterResult(&curSpec, &curOpt)
}

func (this *Registry) DispatchedCommand(spec ExecuteSpec, option Option, pipes *ProcessPipes) {
	for _, hook := range this.hooks {
		hook.DispatchedCommand(spec, option, pipes)
	}
}

var defaultExecuteRegistry = NewRegistry()

func DefaultRegistry() *Registry { return defaultExecuteRegistry }
