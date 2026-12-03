package worker

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/user00265/signalbook/internal/queue"
	"github.com/user00265/signalbook/internal/refdata"
)

// Task type identifiers for scheduled reference data fetchers.
const (
	TaskRefDataDXCC            = "refdata.dxcc"
	TaskRefDataSolar           = "refdata.solar"
	TaskRefDataTLE             = "refdata.tle"
	TaskRefDataLoTWConfig      = "refdata.lotw_config"
	TaskRefDataNORAD           = "refdata.norad"
	TaskRefDataLoTWActivity    = "refdata.lotw_activity"
	TaskRefDataEQSLActivity    = "refdata.eqsl_activity"
	TaskRefDataSOTA            = "refdata.sota"
	TaskRefDataWWFF            = "refdata.wwff"
	TaskRefDataPOTA            = "refdata.pota"
	TaskRefDataIOTA            = "refdata.iota"
	TaskRefDataDOK             = "refdata.dok"
	TaskRefDataRDA             = "refdata.rda"
	TaskRefDataSCP             = "refdata.scp"
	TaskRefDataVUCC            = "refdata.vucc"
	TaskRefDataHamsOfNote      = "refdata.hams_of_note"
	TaskRefDataContestCalendar = "refdata.contest_calendar"
	TaskRefDataDXpeditions     = "refdata.dxpeditions"
	TaskRefDataAMSATStatus     = "refdata.amsat_status"
	TaskRefDataCQZones         = "refdata.cq_zones"
	TaskRefDataITUZones        = "refdata.itu_zones"
	TaskRefDataAdmin1          = "refdata.admin1_boundaries"
)

const (
	cadence15m     = 15 * time.Minute
	cadenceHourly  = time.Hour
	cadence12h     = 12 * time.Hour
	cadenceDaily   = 24 * time.Hour
	cadenceWeekly  = 168 * time.Hour
	cadenceMonthly = 720 * time.Hour
)

// RefTaskDef describes a scheduled reference data refresh task shared by the
// worker runtime and web API.
type RefTaskDef struct {
	Name     string
	Label    string
	Cadence  string
	Interval time.Duration
	syncFn   func(context.Context, *refdata.Service) (string, error)
}

var refTaskDefs = []RefTaskDef{
	{
		Name:     TaskRefDataDXCC,
		Label:    "DXCC entities, prefixes, exceptions (ClubLog cty.xml)",
		Cadence:  "weekly",
		Interval: cadenceWeekly,
		syncFn:   func(ctx context.Context, svc *refdata.Service) (string, error) { return svc.SyncDXCC(ctx) },
	},
	{
		Name:     TaskRefDataSolar,
		Label:    "Solar and band conditions (HamQSL)",
		Cadence:  "hourly",
		Interval: cadenceHourly,
		syncFn:   func(ctx context.Context, svc *refdata.Service) (string, error) { return svc.SyncSolar(ctx) },
	},
	{
		Name:     TaskRefDataLoTWConfig,
		Label:    "LoTW satellite and config list (config.tq6)",
		Cadence:  "weekly",
		Interval: cadenceWeekly,
		syncFn:   func(ctx context.Context, svc *refdata.Service) (string, error) { return svc.SyncLoTWConfig(ctx) },
	},
	{
		Name:     TaskRefDataNORAD,
		Label:    "NORAD ID mapping (df2et lotw_norad.csv)",
		Cadence:  "weekly",
		Interval: cadenceWeekly,
		syncFn:   func(ctx context.Context, svc *refdata.Service) (string, error) { return svc.SyncNORAD(ctx) },
	},
	{
		Name:     TaskRefDataTLE,
		Label:    "Satellite TLEs (AMSAT / Celestrak)",
		Cadence:  "daily",
		Interval: cadenceDaily,
		syncFn:   func(ctx context.Context, svc *refdata.Service) (string, error) { return svc.SyncTLEs(ctx) },
	},
	{
		Name:     TaskRefDataLoTWActivity,
		Label:    "LoTW user activity (lotw-user-activity.csv)",
		Cadence:  "weekly",
		Interval: cadenceWeekly,
		syncFn:   func(ctx context.Context, svc *refdata.Service) (string, error) { return svc.SyncLoTWActivity(ctx) },
	},
	{
		Name:     TaskRefDataEQSLActivity,
		Label:    "eQSL user activity (eQSLMemberList.csv)",
		Cadence:  "weekly",
		Interval: cadenceWeekly,
		syncFn:   func(ctx context.Context, svc *refdata.Service) (string, error) { return svc.SyncEQSLActivity(ctx) },
	},
	{
		Name:     TaskRefDataSOTA,
		Label:    "SOTA summits (summitslist.csv)",
		Cadence:  "weekly",
		Interval: cadenceWeekly,
		syncFn:   func(ctx context.Context, svc *refdata.Service) (string, error) { return svc.SyncSOTA(ctx) },
	},
	{
		Name:     TaskRefDataWWFF,
		Label:    "WWFF directory (wwff_directory.csv)",
		Cadence:  "weekly",
		Interval: cadenceWeekly,
		syncFn:   func(ctx context.Context, svc *refdata.Service) (string, error) { return svc.SyncWWFF(ctx) },
	},
	{
		Name:     TaskRefDataPOTA,
		Label:    "POTA parks (all_parks_ext.csv)",
		Cadence:  "weekly",
		Interval: cadenceWeekly,
		syncFn:   func(ctx context.Context, svc *refdata.Service) (string, error) { return svc.SyncPOTA(ctx) },
	},
	{
		Name:     TaskRefDataIOTA,
		Label:    "IOTA islands (fulllist.json)",
		Cadence:  "monthly",
		Interval: cadenceMonthly,
		syncFn:   func(ctx context.Context, svc *refdata.Service) (string, error) { return svc.SyncIOTA(ctx) },
	},
	{
		Name:     TaskRefDataDOK,
		Label:    "DARC DOK and SDOK (dok_and_sdok.txt)",
		Cadence:  "monthly",
		Interval: cadenceMonthly,
		syncFn:   func(ctx context.Context, svc *refdata.Service) (string, error) { return svc.SyncDOK(ctx) },
	},
	{
		Name:     TaskRefDataRDA,
		Label:    "RDA districts (rda_eng.txt)",
		Cadence:  "monthly",
		Interval: cadenceMonthly,
		syncFn:   func(ctx context.Context, svc *refdata.Service) (string, error) { return svc.SyncRDA(ctx) },
	},
	{
		Name:     TaskRefDataSCP,
		Label:    "Super Check Partial (clublog.scp.gz)",
		Cadence:  "weekly",
		Interval: cadenceWeekly,
		syncFn:   func(ctx context.Context, svc *refdata.Service) (string, error) { return svc.SyncSCP(ctx) },
	},
	{
		Name:     TaskRefDataVUCC,
		Label:    "VUCC grids (vuccgrids.dat)",
		Cadence:  "monthly",
		Interval: cadenceMonthly,
		syncFn:   func(ctx context.Context, svc *refdata.Service) (string, error) { return svc.SyncVUCCGrids(ctx) },
	},
	{
		Name:     TaskRefDataHamsOfNote,
		Label:    "Hams of note (hams-of-note.txt)",
		Cadence:  "weekly",
		Interval: cadenceWeekly,
		syncFn:   func(ctx context.Context, svc *refdata.Service) (string, error) { return svc.SyncHamsOfNote(ctx) },
	},
	{
		Name:     TaskRefDataContestCalendar,
		Label:    "Contest calendar (WA7BNM RSS)",
		Cadence:  "every 12h",
		Interval: cadence12h,
		syncFn:   func(ctx context.Context, svc *refdata.Service) (string, error) { return svc.SyncContestCalendar(ctx) },
	},
	{
		Name:     TaskRefDataDXpeditions,
		Label:    "DXpeditions (NG3K ADXO XML)",
		Cadence:  "every 12h",
		Interval: cadence12h,
		syncFn:   func(ctx context.Context, svc *refdata.Service) (string, error) { return svc.SyncDXpeditions(ctx) },
	},
	{
		Name:     TaskRefDataAMSATStatus,
		Label:    "AMSAT status reports",
		Cadence:  "every 15m",
		Interval: cadence15m,
		syncFn:   func(ctx context.Context, svc *refdata.Service) (string, error) { return svc.SyncAMSATStatus(ctx) },
	},
	{
		Name:     TaskRefDataCQZones,
		Label:    "CQ zone boundaries (GeoJSON)",
		Cadence:  "monthly",
		Interval: cadenceMonthly,
		syncFn:   func(ctx context.Context, svc *refdata.Service) (string, error) { return svc.SyncCQZones(ctx) },
	},
	{
		Name:     TaskRefDataITUZones,
		Label:    "ITU zone boundaries (GeoJSON)",
		Cadence:  "monthly",
		Interval: cadenceMonthly,
		syncFn:   func(ctx context.Context, svc *refdata.Service) (string, error) { return svc.SyncITUZones(ctx) },
	},
	{
		Name:     TaskRefDataAdmin1,
		Label:    "Administrative boundaries (Natural Earth Admin-1 GeoJSON)",
		Cadence:  "monthly",
		Interval: cadenceMonthly,
		syncFn:   func(ctx context.Context, svc *refdata.Service) (string, error) { return svc.SyncAdmin1Boundaries(ctx) },
	},
}

// RefTaskDefs returns a copy of all scheduled reference data task definitions.
func RefTaskDefs() []RefTaskDef {
	out := make([]RefTaskDef, len(refTaskDefs))
	copy(out, refTaskDefs)
	return out
}

// RegisterRefDataTasks registers all reference data sync handlers and periodic
// schedules on rt.
func RegisterRefDataTasks(rt *Runtime, svc *refdata.Service, logger *slog.Logger) {
	if rt == nil || svc == nil {
		return
	}
	if logger == nil {
		logger = slog.Default()
	}

	for idx, def := range refTaskDefs {
		taskDef := def
		startupDelay := time.Duration(idx+1) * 2 * time.Second
		rt.Register(taskDef.Name, func(ctx context.Context, job queue.Job) error {
			enabled, checkErr := svc.IsTaskEnabled(ctx, taskDef.Name)
			if checkErr != nil {
				logger.WarnContext(
					ctx,
					"failed to check reference data task enabled state",
					"task", taskDef.Name,
					"job_id", job.ID,
					"err", checkErr,
				)
			} else if !enabled {
				logger.DebugContext(
					ctx,
					"skipping disabled reference data task",
					"task", taskDef.Name,
					"job_id", job.ID,
				)
				return nil
			}

			start := time.Now()
			result, runErr := taskDef.syncFn(ctx, svc)
			if recErr := svc.RecordTaskRun(ctx, taskDef.Name, taskDef.Cadence, result, runErr); recErr != nil {
				logger.WarnContext(
					ctx,
					"failed to record reference data task state",
					"task", taskDef.Name,
					"job_id", job.ID,
					"err", recErr,
				)
			}
			if runErr != nil {
				logger.ErrorContext(
					ctx,
					"reference data task failed",
					"task", taskDef.Name,
					"job_id", job.ID,
					"duration", time.Since(start),
					"err", runErr,
				)
				var statusErr *refdata.HTTPStatusError
				if taskDef.Name == TaskRefDataSolar || (errors.As(runErr, &statusErr) && statusErr.StatusCode >= 400 && statusErr.StatusCode < 500) {
					return queue.NoRetry(runErr)
				}
				return runErr
			}

			logger.InfoContext(
				ctx,
				"reference data task completed",
				"task", taskDef.Name,
				"job_id", job.ID,
				"result", result,
				"duration", time.Since(start),
			)
			return nil
		})

		leaseTTL := 5 * time.Minute
		if taskDef.Interval < leaseTTL {
			leaseTTL = taskDef.Interval
		}
		rt.RegisterSchedule(ScheduledTask{
			Name:          taskDef.Name,
			TaskType:      taskDef.Name,
			Interval:      taskDef.Interval,
			CheckInterval: time.Minute,
			LeaseTTL:      leaseTTL,
			MaxAttempts:   1,
			RunOnStartup:  true,
			StartupDelay:  startupDelay,
			ShouldEnqueue: func(ctx context.Context) bool {
				due, err := svc.IsTaskDue(ctx, taskDef.Name, taskDef.Interval)
				if err != nil {
					logger.WarnContext(ctx, "failed to check reference data task due state", "task", taskDef.Name, "err", err)
					return false
				}
				if !due && taskDef.Name == TaskRefDataTLE && svc.NeedsTransponderBackfill(ctx) {
					return true
				}
				return due
			},
		})
	}
}
