package aws

// ProfileOf picks the profile in this order: the --profile flag, then
// AWS_PROFILE. The result can be empty, and the caller then sets its default.
func ProfileOf(flag string, getenv func(string) string) string {
	return firstSet(flag, getenv("AWS_PROFILE"))
}

// RegionOf picks the region in this order: the --region flag, AWS_REGION, then
// AWS_DEFAULT_REGION. The aws program reads the same two variables. The
// result can be empty.
func RegionOf(flag string, getenv func(string) string) string {
	return firstSet(flag, getenv("AWS_REGION"), getenv("AWS_DEFAULT_REGION"))
}

// firstSet returns the first value that is not empty. The caller puts the
// strongest source first.
func firstSet(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
