package main

// ---------------------------------------------------------------------------
//
// This program can be run either on primary or a remote server
// Requires access to Factum API
//
// ---------------------------------------------------------------------------

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/alecthomas/kong"

	cmdbase "github.com/abundo/factum2/cmd"
	"github.com/abundo/factum2/internal/buildinfo"
	"github.com/abundo/factum2/internal/factum"
	"github.com/abundo/factum2/internal/util"
)

type agentParams struct {
	cmdbase.ParamsAgent `embed:""`
}

type getDeviceCmd struct {
	agentParams `embed:""`
	Name        string `short:"n" required:""`
}

type getDevicesCmd struct {
	agentParams `embed:""`
}

type syncTargetsCmd struct {
	agentParams `embed:""`
}

type syncTriggerCmd struct {
	agentParams `embed:""`
	Target      string `short:"t" required:""`
}

type syncAllCmd struct {
	agentParams `embed:""`
}

type syncCmd struct {
	All     syncAllCmd     `cmd:"" help:"Trigger every enabled sync target as one job - same as the web UI's \"Sync all\" button"`
	Targets syncTargetsCmd `cmd:"" help:"List the sync targets currently enabled in Settings"`
	Trigger syncTriggerCmd `cmd:"" help:"Trigger a single sync target and wait for it to finish"`
}

func (c *syncCmd) Run(ctx *kong.Context) error {
	return cmdbase.HelpIfLeaf(ctx, "sync")
}

type CLI struct {
	Version    kong.VersionFlag           `short:"v" help:"Print version and quit"`
	GetDevice  getDeviceCmd               `cmd:"" name:"get-device"`
	GetDevices getDevicesCmd              `cmd:"" name:"get-devices"`
	Migrate    cmdbase.MigrateCmd         `cmd:"" help:"Apply schema migrations. Stop factum2-web first if it is running — do not migrate while the GUI holds the database."`
	ShowConfig cmdbase.ShowConfigAgentCmd `cmd:"" help:"Show configuration"`
	Sync       syncCmd                    `cmd:"" help:"Trigger sync jobs"`
}

// syncJobTimeout/syncPollInterval bound how long we wait for a job's tasks
// to all report finished - matches the frontend's 3s job-list poll
// (SyncOverviewPage.vue), just faster, since this is a blocking CLI call
// rather than a background UI refresh. syncJobTimeout covers both a
// single-target trigger and "sync all": since worker.RemoteManager now
// dispatches a batch's targets one at a time instead of all at once (see
// StartJob), "sync all" waits for roughly sum(subjob durations) rather
// than max(subjob durations), so this needs to be generous enough to
// cover every enabled target's sync back-to-back, not just the slowest
// one.
const (
	syncJobTimeout   = 30 * time.Minute
	syncPollInterval = 1500 * time.Millisecond
)

// waitForJob polls job history until jobID's row has FinishedAt set - a
// Job's FinishedAt is only stamped once every one of its JobTasks reports
// completion (worker.RemoteManager.resolveTask), so this covers both a
// single-target trigger (one task) and "sync all" (one task per target)
// with the same wait.
func waitForJob(client *factum.FactumClient, jobID uint) (*factum.Job, error) {
	deadline := time.Now().Add(syncJobTimeout)
	for time.Now().Before(deadline) {
		jobs, err := client.GetJobs()
		if err != nil {
			return nil, err
		}
		for _, job := range jobs {
			if job.ID == jobID {
				if job.FinishedAt != nil {
					return &job, nil
				}
				break
			}
		}
		time.Sleep(syncPollInterval)
	}
	return nil, fmt.Errorf("timed out waiting for job %d to finish", jobID)
}

func (c *getDeviceCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	var err error
	factumClient := factum.NewFactumClient(&c.Config.Factum)
	data, err := factumClient.GetDevice(c.Name)
	if err != nil {
		return err
	}
	util.Pprint(data)
	return err
}

func (c *getDevicesCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	var err error
	factumClient := factum.NewFactumClient(&c.Config.Factum)
	data, err := factumClient.GetDevices()
	if err != nil {
		return err
	}
	util.Pprint(data)
	return err
}

func (c *syncTargetsCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	client := factum.NewFactumClient(&c.Config.Factum)
	targets, err := client.GetSyncTargets()
	if err != nil {
		return err
	}
	util.Pprint(targets)
	return nil
}

func (c *syncTriggerCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	client := factum.NewFactumClient(&c.Config.Factum)
	jobID, err := client.TriggerSync(c.Target)
	if err != nil {
		return err
	}
	fmt.Printf("%s: queued (job %d)\n", c.Target, jobID)
	job, err := waitForJob(client, jobID)
	if err != nil {
		return err
	}
	for _, task := range job.Tasks {
		if task.Target == c.Target && task.ExitCode != 0 {
			return fmt.Errorf("%s: sync failed (exit code %d)", c.Target, task.ExitCode)
		}
	}
	fmt.Printf("%s: done\n", c.Target)
	return nil
}

// all mirrors SyncOverviewPage.vue's "Sync all" button: one job
// dispatching every enabled target in turn, sources before
// destinations (server-side, worker.RemoteManager.StartJob /
// worker.SequencedSyncAllTargets), waiting for each to finish
// before starting the next.
func (c *syncAllCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	client := factum.NewFactumClient(&c.Config.Factum)

	jobID, err := client.TriggerSyncAll()
	if err != nil {
		return err
	}
	fmt.Printf("sync all: queued (job %d)\n", jobID)

	job, err := waitForJob(client, jobID)
	if err != nil {
		return err
	}

	var failed []string
	for _, task := range job.Tasks {
		if task.ExitCode != 0 {
			fmt.Printf("%s: failed (exit code %d)\n", task.Target, task.ExitCode)
			failed = append(failed, task.Target)
			continue
		}
		fmt.Printf("%s: done\n", task.Target)
	}

	if len(failed) > 0 {
		return fmt.Errorf("sync all finished with errors: %s", strings.Join(failed, ", "))
	}
	fmt.Printf("sync all: %d target(s) synced successfully\n", len(job.Tasks))
	return nil
}

func main() {
	cmdbase.Run(&CLI{}, os.Args[1:], "factum2", "Manage Factum", buildinfo.Version)
}
