package job

import (
	"encoding/json"
	"strings"
	"time"
)

// State is the state of an instance. Every cloud uses the same five words, so
// scripts and filters work on all clouds. Each cloud part maps its own words
// to them (ADR 0012).
type State string

// The states of an instance. A deleted instance is terminated on every cloud.
// A stopped GCE instance is stopped, not terminated, because it can start again.
const (
	StatePending    State = "pending"
	StateRunning    State = "running"
	StateStopping   State = "stopping"
	StateStopped    State = "stopped"
	StateTerminated State = "terminated"
)

// ParseState returns the state that word names. It accepts only the five
// words in lower case, and reports false for any other word.
func ParseState(word string) (State, bool) {
	switch s := State(word); s {
	case StatePending, StateRunning, StateStopping, StateStopped, StateTerminated:
		return s, true
	}
	return "", false
}

// Instance is one instance of any cloud. The JSON keys are the ones that
// ADR 0012 sets for `ls -o json`. It holds plain data only, so a plugin can
// send it over gRPC.
type Instance struct {
	Cloud     string            `json:"cloud"`
	Name      string            `json:"name"`
	ID        string            `json:"id"`
	State     State             `json:"state"`
	Type      string            `json:"type"`
	PrivateIP string            `json:"private_ip"`
	PublicIP  string            `json:"public_ip"`
	Zone      string            `json:"zone"`
	Created   time.Time         `json:"created"`
	Labels    map[string]string `json:"labels"`
}

// MarshalJSON prints missing labels as {}, not null, so a script reads one
// type for the key.
func (i Instance) MarshalJSON() ([]byte, error) {
	type plain Instance // has no MarshalJSON, so the call below does not loop
	if i.Labels == nil {
		i.Labels = map[string]string{}
	}
	return json.Marshal(plain(i))
}

// Label is the text of one row in a pick list. It joins name, ID, zone, and
// state, and skips what is empty. Names are not unique (EC2 by ID, GCE by
// zone), so the ID or the zone tells two equal names apart.
func (i Instance) Label() string {
	var detail []string
	if i.Name != "" && i.ID != "" {
		detail = append(detail, i.ID)
	}
	if i.Zone != "" {
		detail = append(detail, i.Zone)
	}
	detail = append(detail, string(i.State))
	head := i.Name
	if head == "" {
		head = i.ID
	}
	return head + " (" + strings.Join(detail, ", ") + ")"
}
