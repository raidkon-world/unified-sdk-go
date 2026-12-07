package async

func All[T any](promises []PromiseInterface[T]) ([]T, error) {
	if len(promises) == 0 {
		return []T{}, nil
	}
	out := make([]T, len(promises))
	for i, p := range promises {
		v, err := Await(p)
		if err != nil {
			for _, other := range promises {
				if c, ok := other.(CallPromiseInterface[T]); ok {
					c.Cancel()
				}
			}
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

type PromiseSettledResult[T any] struct {
	Status string
	Value  T
	Reason error
}

func AllSettled[T any](promises []PromiseInterface[T]) []PromiseSettledResult[T] {
	results := make([]PromiseSettledResult[T], 0, len(promises))
	for _, p := range promises {
		v, err := Await(p)
		if err != nil {
			results = append(results, PromiseSettledResult[T]{Status: "rejected", Reason: err})
			continue
		}
		results = append(results, PromiseSettledResult[T]{Status: "fulfilled", Value: v})
	}
	return results
}

func Any[T any](promises []PromiseInterface[T]) (T, error) {
	var zero T
	if len(promises) == 0 {
		return zero, &AggregateError{}
	}
	errs := make([]error, 0, len(promises))
	for _, p := range promises {
		v, err := Await(p)
		if err == nil {
			return v, nil
		}
		errs = append(errs, err)
	}
	return zero, &AggregateError{Errors: errs}
}

func Race[T any](promises []PromiseInterface[T]) (T, error) {
	var zero T
	if len(promises) == 0 {
		return zero, &AggregateError{}
	}
	result := make(chan struct {
		v   T
		err error
	}, len(promises))
	for _, p := range promises {
		go func(pr PromiseInterface[T]) {
			v, err := Await(pr)
			result <- struct {
				v   T
				err error
			}{v: v, err: err}
		}(p)
	}
	r := <-result
	return r.v, r.err
}
