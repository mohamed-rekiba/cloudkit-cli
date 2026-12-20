// Package gcptest makes sample gcloud JSON for tests. A test of a command
// package feeds it to a fake runner, so no test needs a real gcloud.
package gcptest

import (
	"fmt"
	"strings"
)

// InstanceJSON makes the JSON of one instance as gcloud prints it. An empty
// publicIP leaves out the access config, as for an instance with no public
// address.
func InstanceJSON(name, id, zone, status, privateIP, publicIP string, labels string) string {
	access := ""
	if publicIP != "" {
		access = fmt.Sprintf(`{"natIP": %q}`, publicIP)
	}
	return fmt.Sprintf(`{
  "name": %q, "id": %q, "status": %q,
  "machineType": "https://www.googleapis.com/compute/v1/projects/my-project/zones/%s/machineTypes/e2-medium",
  "zone": "https://www.googleapis.com/compute/v1/projects/my-project/zones/%s",
  "creationTimestamp": "2026-12-01T00:00:00.000-08:00",
  "labels": %s,
  "networkInterfaces": [{"networkIP": %q, "accessConfigs": [%s]}]
}`, name, id, status, zone, zone, labels, privateIP, access)
}

// JSONList wraps items in a JSON array, the shape of a gcloud list call.
func JSONList(items ...string) string { return "[" + strings.Join(items, ",") + "]" }

// GroupJSON makes the JSON of one managed instance group. Like gcloud, it
// sets region on a regional group and zone on a zonal one.
func GroupJSON(name, scope, location string, size int) string {
	field := "zone"
	if scope == "regional" {
		field = "region"
	}
	return fmt.Sprintf(`{
  "name": %q, "targetSize": %d, "baseInstanceName": %q,
  %q: "https://www.googleapis.com/compute/v1/projects/my-project/%ss/%s",
  "instanceTemplate": "https://www.googleapis.com/compute/v1/projects/my-project/global/instanceTemplates/web-v2",
  "status": {"isStable": true}
}`, name, size, name, field, field, location)
}
