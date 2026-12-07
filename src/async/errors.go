package async

type AsyncError struct {
	Message string
}

func (this *AsyncError) Error() string {
	if this.Message == "" {
		return "async error"
	}
	return this.Message
}

type TimeoutError struct {
	AsyncError
}

type CallCancelledError struct {
	AsyncError
}

type AggregateError struct {
	Errors []error
}

func (this *AggregateError) Error() string {
	if len(this.Errors) == 0 {
		return "aggregate error"
	}
	return this.Errors[0].Error()
}
