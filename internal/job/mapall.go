package job

// MapAll maps each item of list to an Instance with toJob. The result is never
// nil: an empty list must print as [] in JSON, not null.
func MapAll[T any](list []T, toJob func(T) Instance) []Instance {
	out := make([]Instance, len(list))
	for i, item := range list {
		out[i] = toJob(item)
	}
	return out
}
