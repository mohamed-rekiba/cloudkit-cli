package awscmd

import (
	"encoding/json"
	"strconv"
)

// ssmArgs puts the --profile and --region flags after args, for each one
// that is set.
func ssmArgs(f *awsFlags, args ...string) []string {
	if f.profile != "" {
		args = append(args, "--profile", f.profile)
	}
	if f.region != "" {
		args = append(args, "--region", f.region)
	}
	return args
}

// ssmForwardArgs returns the aws arguments of an SSM port forward to target.
// A host makes the SSM document reach that host through target, such as a
// database behind an instance. EC2 and ECS share this code.
func ssmForwardArgs(f *awsFlags, target, host string, remote, local int) ([]string, error) {
	params := map[string][]string{"portNumber": {strconv.Itoa(remote)}, "localPortNumber": {strconv.Itoa(local)}}
	doc := "AWS-StartPortForwardingSession"
	if host != "" {
		params["host"] = []string{host}
		doc = "AWS-StartPortForwardingSessionToRemoteHost"
	}
	js, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	return ssmArgs(f, "ssm", "start-session", "--target", target, "--document-name", doc, "--parameters", string(js)), nil
}
