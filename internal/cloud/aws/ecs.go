package aws

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	ecstypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// ECSContext is the cluster and service that a user picked with `ck aws ecs
// use`, so later commands need no flags. Each profile has its own.
type ECSContext struct {
	Cluster string `json:"cluster"`
	Service string `json:"service,omitempty"`
}

// ECSContextFile returns the path of the saved context of a profile. It
// follows the XDG rule: XDG_CONFIG_HOME if set, else ~/.config. The path has
// no Windows special case, so it works the same on every system.
func ECSContextFile(getenv func(string) string, profile string) (string, error) {
	dir := getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home := homeDir(getenv)
		if home == "" {
			return "", errors.New("cannot find the config folder: set XDG_CONFIG_HOME or HOME (USERPROFILE on Windows)")
		}
		dir = filepath.Join(home, ".config")
	}
	// A profile name can hold "/" or "..". The escape keeps the file inside the
	// folder, and it maps two different names to two different files.
	return filepath.Join(dir, "cloudkit", "ecs-"+url.PathEscape(profile)+".json"), nil
}

// LoadECSContext reads a saved context. No file means the user has not run
// `ck aws ecs use` yet, so the result is empty and there is no error. A file
// with bad JSON is an error, because the user edited it by hand.
func LoadECSContext(path string) (ECSContext, error) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: the path comes from ECSContextFile, under the config folder
	if errors.Is(err, os.ErrNotExist) {
		return ECSContext{}, nil
	}
	if err != nil {
		return ECSContext{}, fmt.Errorf("read the saved ECS context: %w", err)
	}
	var c ECSContext
	if err := json.Unmarshal(data, &c); err != nil {
		return ECSContext{}, ui.Hint(fmt.Errorf("the saved ECS context %s is not valid JSON: %w", path, err), "ck aws ecs use <cluster>")
	}
	return c, nil
}

// SaveECSContext writes a context. It writes a temp file in the same folder
// and renames it over the target. A rename inside one folder is atomic, so a
// crash leaves the old file or the new file, never half of one.
func SaveECSContext(path string, c ECSContext) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("make the config folder: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".ecs-*.tmp")
	if err != nil {
		return fmt.Errorf("write the saved ECS context: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // cleans up after a failure; after a good rename the file is gone and this does nothing
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write the saved ECS context: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write the saved ECS context: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("write the saved ECS context: %w", err)
	}
	return nil
}

// ECSService is the summary of one service for `ck aws ecs describe`. The
// json tags are the keys of `-o json`.
type ECSService struct {
	Name           string `json:"name"`
	Cluster        string `json:"cluster"`
	Status         string `json:"status"`
	Running        int32  `json:"running"`
	Pending        int32  `json:"pending"`
	Desired        int32  `json:"desired"`
	TaskDefinition string `json:"task_definition"`
	ExecEnabled    bool   `json:"exec_enabled"`
}

// Container is one container of a task, with the facts that exec and logs
// need.
type Container struct {
	Name   string `json:"name"`
	Image  string `json:"image"`
	Status string `json:"status"`
	// ExecAgent is the status of the ExecuteCommandAgent. It is empty when ECS
	// Exec has not started an agent in this container.
	ExecAgent string `json:"exec_agent"`
	// RuntimeID is the ID from the container runtime. ECS sets it only when
	// the container starts.
	RuntimeID string `json:"runtime_id,omitempty"`
}

// SSMTarget builds the target string of Session Manager for a container:
// ecs:<cluster>_<task ID>_<runtime ID>. Without a runtime ID, the string would
// point at nothing, so a container that has not started is an error.
func SSMTarget(t Task, container string) (string, error) {
	c, ok := t.Container(container)
	if !ok {
		return "", fmt.Errorf("task %s has no container %q. Its containers: %s", t.ID, container, strings.Join(t.ContainerNames(), ", "))
	}
	if c.RuntimeID == "" {
		return "", fmt.Errorf("container %s of task %s has no runtime ID yet, so it has not started. Wait for it to run, then try again", c.Name, t.ID)
	}
	return "ecs:" + t.Cluster + "_" + t.ID + "_" + c.RuntimeID, nil
}

// Task is one ECS task. Status is what ECS sees now, and DesiredStatus is
// what ECS works toward.
type Task struct {
	ID                string      `json:"id"`
	Cluster           string      `json:"cluster"`
	Service           string      `json:"service"`
	Status            string      `json:"status"`
	DesiredStatus     string      `json:"desired_status"`
	TaskDefinition    string      `json:"task_definition"`
	TaskDefinitionArn string      `json:"task_definition_arn"`
	ExecEnabled       bool        `json:"exec_enabled"`
	CreatedAt         time.Time   `json:"created_at"`
	StartedAt         time.Time   `json:"started_at"`
	StoppedReason     string      `json:"stopped_reason,omitempty"`
	Containers        []Container `json:"containers"`
}

// Label is the text of a task in a pick list. The service and the containers
// help the user tell tasks apart, since task IDs are long hashes.
func (t Task) Label() string {
	s := t.ID + " (" + t.Status
	if t.Service != "" {
		s += ", service " + t.Service
	}
	names := make([]string, len(t.Containers))
	for i, c := range t.Containers {
		names[i] = c.Name
	}
	return s + ", " + strings.Join(names, " ") + ")"
}

// Container finds a container by name. The bool is false when none matches.
func (t Task) Container(name string) (Container, bool) {
	for _, c := range t.Containers {
		if c.Name == name {
			return c, true
		}
	}
	return Container{}, false
}

// ContainerNames lists the container names in the order that ECS gives.
func (t Task) ContainerNames() []string {
	names := make([]string, len(t.Containers))
	for i, c := range t.Containers {
		names[i] = c.Name
	}
	return names
}

// last cuts an ARN down to its short name. The ARN of a cluster, a service,
// or a task ends with the name or the ID, after the last slash. A plain name
// has no slash, and it stays as it is.
func last(arn string) string {
	return arn[strings.LastIndex(arn, "/")+1:]
}

// ListClusters returns every cluster name in sorted order, so a pick list is
// stable. It reads all pages.
func ListClusters(ctx context.Context, c ECS) ([]string, error) {
	var names []string
	p := ecs.NewListClustersPaginator(c, &ecs.ListClustersInput{})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("list the clusters: %w", err)
		}
		for _, arn := range page.ClusterArns {
			names = append(names, last(arn))
		}
	}
	slices.Sort(names)
	return names, nil
}

// ListServices returns the service names of a cluster in sorted order. It
// reads all pages.
func ListServices(ctx context.Context, c ECS, cluster string) ([]string, error) {
	var names []string
	p := ecs.NewListServicesPaginator(c, &ecs.ListServicesInput{Cluster: sdk.String(cluster)})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("list the services of cluster %s: %w", cluster, err)
		}
		for _, arn := range page.ServiceArns {
			names = append(names, last(arn))
		}
	}
	slices.Sort(names)
	return names, nil
}

// DescribeService returns one service. An unknown name is not an API error:
// ECS returns an empty list, so this function turns that into a hint.
func DescribeService(ctx context.Context, c ECS, cluster, service string) (ECSService, error) {
	out, err := c.DescribeServices(ctx, &ecs.DescribeServicesInput{Cluster: sdk.String(cluster), Services: []string{service}})
	if err != nil {
		return ECSService{}, fmt.Errorf("describe service %s: %w", service, err)
	}
	if len(out.Services) == 0 {
		return ECSService{}, ui.Hint(fmt.Errorf("no service %q in cluster %q", service, cluster), "ck aws ecs services -c "+cluster)
	}
	s := out.Services[0]
	return ECSService{
		Name:           sdk.ToString(s.ServiceName),
		Cluster:        cluster,
		Status:         sdk.ToString(s.Status),
		Running:        s.RunningCount,
		Pending:        s.PendingCount,
		Desired:        s.DesiredCount,
		TaskDefinition: last(sdk.ToString(s.TaskDefinition)),
		ExecEnabled:    s.EnableExecuteCommand,
	}, nil
}

// describeTasksLimit is the cap of ECS on the IDs in one DescribeTasks call.
const describeTasksLimit = 100

// ListTasks returns the tasks of a cluster, or of one service. ListTasks
// answers with ARNs only, so the function lists them first and then describes
// them in batches. By default, only running tasks show. With all, the stopped
// tasks that ECS still keeps show too. The result is sorted by ID.
func ListTasks(ctx context.Context, c ECS, cluster, service string, all bool) ([]Task, error) {
	statuses := []ecstypes.DesiredStatus{ecstypes.DesiredStatusRunning}
	if all {
		statuses = append(statuses, ecstypes.DesiredStatusStopped)
	}
	var arns []string
	for _, status := range statuses {
		in := &ecs.ListTasksInput{Cluster: sdk.String(cluster), DesiredStatus: status}
		if service != "" {
			in.ServiceName = sdk.String(service)
		}
		p := ecs.NewListTasksPaginator(c, in)
		for p.HasMorePages() {
			page, err := p.NextPage(ctx)
			if err != nil {
				return nil, fmt.Errorf("list the tasks of cluster %s: %w", cluster, err)
			}
			arns = append(arns, page.TaskArns...)
		}
	}
	var tasks []Task
	for chunk := range slices.Chunk(arns, describeTasksLimit) {
		out, err := c.DescribeTasks(ctx, &ecs.DescribeTasksInput{Cluster: sdk.String(cluster), Tasks: chunk})
		if err != nil {
			return nil, fmt.Errorf("describe the tasks of cluster %s: %w", cluster, err)
		}
		// A task can end between the list call and this call. ECS then reports it
		// in out.Failures, not as an error, and the list leaves it out.
		for _, t := range out.Tasks {
			tasks = append(tasks, toTask(cluster, t))
		}
	}
	slices.SortFunc(tasks, func(a, b Task) int { return strings.Compare(a.ID, b.ID) })
	return tasks, nil
}

// DescribeTask returns one task. ECS takes a task ID or a full ARN. An unknown
// task gives an empty list, which this function turns into a hint.
func DescribeTask(ctx context.Context, c ECS, cluster, task string) (Task, error) {
	out, err := c.DescribeTasks(ctx, &ecs.DescribeTasksInput{Cluster: sdk.String(cluster), Tasks: []string{task}})
	if err != nil {
		return Task{}, fmt.Errorf("describe task %s: %w", task, err)
	}
	if len(out.Tasks) == 0 {
		return Task{}, ui.Hint(fmt.Errorf("no task %q in cluster %q", task, cluster), "ck aws ecs tasks -c "+cluster)
	}
	return toTask(cluster, out.Tasks[0]), nil
}

// toTask maps the SDK type to Task. The caller passes the cluster name, so
// the Task holds the short name and not the ARN.
func toTask(cluster string, t ecstypes.Task) Task {
	out := Task{
		ID:                last(sdk.ToString(t.TaskArn)),
		Cluster:           cluster,
		Status:            sdk.ToString(t.LastStatus),
		DesiredStatus:     sdk.ToString(t.DesiredStatus),
		TaskDefinition:    last(sdk.ToString(t.TaskDefinitionArn)),
		TaskDefinitionArn: sdk.ToString(t.TaskDefinitionArn),
		ExecEnabled:       t.EnableExecuteCommand,
		CreatedAt:         sdk.ToTime(t.CreatedAt),
		StartedAt:         sdk.ToTime(t.StartedAt),
		StoppedReason:     sdk.ToString(t.StoppedReason),
	}
	// ECS marks the owner in the group: "service:<name>" for a service, and
	// something else for a task that a user ran alone.
	if name, ok := strings.CutPrefix(sdk.ToString(t.Group), "service:"); ok {
		out.Service = name
	}
	for _, c := range t.Containers {
		ct := Container{Name: sdk.ToString(c.Name), Image: sdk.ToString(c.Image), Status: sdk.ToString(c.LastStatus), RuntimeID: sdk.ToString(c.RuntimeId)}
		for _, m := range c.ManagedAgents {
			if m.Name == ecstypes.ManagedAgentNameExecuteCommandAgent {
				ct.ExecAgent = sdk.ToString(m.LastStatus)
			}
		}
		out.Containers = append(out.Containers, ct)
	}
	return out
}

// ExecFix builds the command that turns ECS Exec on. The change replaces the
// running tasks, so Cloud Kit shows the command and leaves the choice to the
// user.
func ExecFix(cluster, service string, t Target) string {
	cmd := fmt.Sprintf("aws ecs update-service --cluster %s --service %s --enable-execute-command --force-new-deployment", cluster, service)
	if t.Profile != "" {
		cmd += " --profile " + t.Profile
	}
	if t.Region != "" {
		cmd += " --region " + t.Region
	}
	return cmd
}

// CheckExec tests the three things that ECS Exec needs, in the order that a
// user can fix them: the task runs, exec is on for the task, and the agent
// runs in the container. Each error says what to do next.
func CheckExec(t Task, container string, target Target) error {
	if t.Status != "RUNNING" {
		return fmt.Errorf("task %s is %s, not RUNNING. ECS Exec needs a running task", t.ID, t.Status)
	}
	if !t.ExecEnabled {
		if t.Service == "" {
			return ui.Hint(fmt.Errorf("ECS Exec is off for task %s, and the task is not part of a service. Start a new task with the option --enable-execute-command", t.ID), "aws ecs run-task --enable-execute-command")
		}
		return ui.Hint(fmt.Errorf("ECS Exec is off for task %s. Cloud Kit does not change it. Turn it on with the hint command, which starts a new deployment, then run this command again", t.ID),
			ExecFix(t.Cluster, t.Service, target))
	}
	c, ok := t.Container(container)
	if !ok {
		return fmt.Errorf("task %s has no container %q. Its containers: %s", t.ID, container, strings.Join(t.ContainerNames(), ", "))
	}
	if c.ExecAgent != "RUNNING" {
		status := c.ExecAgent
		if status == "" {
			status = "none"
		}
		return fmt.Errorf("the exec agent is not running in container %s (status: %s). The agent may not be running yet: wait a minute and try again. If it stays down, the task role lacks the ssmmessages permissions (ssmmessages:CreateControlChannel, ssmmessages:CreateDataChannel, ssmmessages:OpenControlChannel, and ssmmessages:OpenDataChannel)",
			c.Name, status)
	}
	return nil
}

// LogSettings tells where a container writes its logs, from the awslogs
// options of the task definition.
type LogSettings struct {
	Group        string
	StreamPrefix string
	// Region is the awslogs-region option. It is empty when the logs live in
	// the same region as the task.
	Region string
}

// ContainerLogs reads the awslogs options of a container from its task
// definition. The logs of another driver are not in CloudWatch, so any other
// driver is an error. The stream prefix is required: without it, the code
// cannot tell the stream of this task from the others in the group.
func ContainerLogs(ctx context.Context, c ECS, taskDefinition, container string) (LogSettings, error) {
	out, err := c.DescribeTaskDefinition(ctx, &ecs.DescribeTaskDefinitionInput{TaskDefinition: sdk.String(taskDefinition)})
	if err != nil {
		return LogSettings{}, fmt.Errorf("describe task definition %s: %w", last(taskDefinition), err)
	}
	if out.TaskDefinition == nil {
		return LogSettings{}, fmt.Errorf("task definition %s is empty", last(taskDefinition))
	}
	for _, d := range out.TaskDefinition.ContainerDefinitions {
		if sdk.ToString(d.Name) != container {
			continue
		}
		lc := d.LogConfiguration
		if lc == nil {
			return LogSettings{}, fmt.Errorf("container %s has no log configuration, so there are no logs to read", container)
		}
		if lc.LogDriver != ecstypes.LogDriverAwslogs {
			return LogSettings{}, fmt.Errorf("container %s uses the %q log driver. ecs logs reads only the awslogs driver", container, lc.LogDriver)
		}
		s := LogSettings{Group: lc.Options["awslogs-group"], StreamPrefix: lc.Options["awslogs-stream-prefix"], Region: lc.Options["awslogs-region"]}
		if s.Group == "" {
			return LogSettings{}, fmt.Errorf("container %s has no awslogs-group option", container)
		}
		if s.StreamPrefix == "" {
			return LogSettings{}, fmt.Errorf("container %s has no awslogs-stream-prefix option, so Cloud Kit cannot tell which log stream is its own", container)
		}
		return s, nil
	}
	return LogSettings{}, fmt.Errorf("task definition %s has no container %q", last(taskDefinition), container)
}

// LogStreamPrefix returns the stream name that the awslogs driver gives a
// container: <prefix>/<container>/<task ID>.
func (s LogSettings) LogStreamPrefix(container, taskID string) string {
	return s.StreamPrefix + "/" + container + "/" + taskID
}

// StopResult reports a task stop. Without a wait, Status is the state right
// after the call.
type StopResult struct {
	ID      string `json:"id"`
	Cluster string `json:"cluster"`
	Reason  string `json:"reason"`
	Status  string `json:"status"`
}

// StopTask asks ECS to stop a task. The call returns before the task stops.
// With wait, it blocks until the status is STOPPED. A zero limit uses the
// same cap as an EC2 wait.
func StopTask(ctx context.Context, c ECS, cluster, task, reason string, wait bool, limit time.Duration) (StopResult, error) {
	out, err := c.StopTask(ctx, &ecs.StopTaskInput{Cluster: sdk.String(cluster), Task: sdk.String(task), Reason: sdk.String(reason)})
	if err != nil {
		return StopResult{}, fmt.Errorf("stop task %s: %w", task, err)
	}
	res := StopResult{ID: task, Cluster: cluster, Reason: reason}
	if out.Task != nil {
		res.Status = sdk.ToString(out.Task.LastStatus)
	}
	if wait {
		if limit == 0 {
			limit = waitLimit
		}
		w := ecs.NewTasksStoppedWaiter(c)
		if err := w.Wait(ctx, &ecs.DescribeTasksInput{Cluster: sdk.String(cluster), Tasks: []string{task}}, limit); err != nil {
			return res, fmt.Errorf("wait for task %s to stop: %w", task, err)
		}
		res.Status = "STOPPED"
	}
	return res, nil
}
