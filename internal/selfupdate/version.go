package selfupdate

import (
	"fmt"
	"regexp"
	"strconv"
)

// semver is the form of a release number: three numbers with dots and an
// optional v. A tag with a suffix, such as -rc1, does not match.
var semver = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)$`)

// Version is the major, minor, and patch numbers of a release, in that
// order, so Compare can go from left to right.
type Version [3]int

// ParseVersion reads "1.2.3" or "v1.2.3". It rejects anything else, such as
// "dev" or the output of git describe, because such a build has no release
// number to compare. The caller treats the error as "cannot compare".
func ParseVersion(s string) (Version, error) {
	m := semver.FindStringSubmatch(s)
	if m == nil {
		return Version{}, fmt.Errorf("%q is not a release version such as 1.2.3", s)
	}
	var v Version
	for i := range v {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return Version{}, fmt.Errorf("%q: %w", s, err)
		}
		v[i] = n
	}
	return v, nil
}

// Compare returns -1, 0, or 1 when v is older than, the same as, or newer than
// other.
func (v Version) Compare(other Version) int {
	for i := range v {
		switch {
		case v[i] < other[i]:
			return -1
		case v[i] > other[i]:
			return 1
		}
	}
	return 0
}

// String writes the version as "1.2.3", with no v.
func (v Version) String() string {
	return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2])
}
