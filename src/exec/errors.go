package exec

type ExecError struct {
	Message string
}

func (this *ExecError) Error() string {
	if this.Message == "" {
		return "exec error"
	}
	return this.Message
}

type CommandError struct{ ExecError }
type TimeoutError struct{ ExecError }
