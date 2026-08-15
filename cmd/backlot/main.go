// Command backlot is the production backend of a film base.
//
// 《欢迎来龙餐馆》因海外战事放弃境外拍摄，改在基地内搭建超过 10 万平方米的中东实景，
// 复刻 200 多栋建筑。这个服务负责把实景搭建与验收、摄影棚档期、拍摄通告单和票房日报
// 管起来。
//
// It ships an HTTP API and a set of subcommands on top of an in-memory store that
// is preloaded with a demo data set.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"backlot/internal/api"
	"backlot/internal/boxoffice"
	"backlot/internal/construction"
	"backlot/internal/errs"
	"backlot/internal/exportx"
	"backlot/internal/pipeline"
	"backlot/internal/report"
	"backlot/internal/schedule"
	"backlot/internal/seed"
	"backlot/internal/store"
)

// version is the build identity reported by the version subcommand.
const version = "backlot 0.5.0"

const usage = `backlot - 影视基地实景搭建与拍摄制作管理服务

usage: backlot <command> [flags]

commands:
  serve       run the HTTP API
  zones       print the build progress of every zone
  structures  print the structures of a zone
  readiness   print whether a shooting day can go ahead
  stages      print the booked hours of every sound stage
  boxoffice   print the box office run of a picture
  wall        print the marketing wall of a picture
  export      write an artefact to disk
  overview    print the film base wide overview
  version     print the build identity
`

// app bundles everything a subcommand needs.
type app struct {
	store        *store.Store
	construction *construction.Service
	schedule     *schedule.Service
	boxOffice    *boxoffice.Service
	report       *report.Service
	pipeline     *pipeline.Runner
	now          func() time.Time
	out          io.Writer
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "backlot:", err)
		os.Exit(exitCode(err))
	}
}

// exitCode maps an error onto a process exit code.
func exitCode(err error) int {
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errs.ErrNotReady):
		return 4
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return 3
	case errors.Is(err, errs.ErrInvalid):
		return 2
	default:
		return 1
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(out, usage)
		return nil
	}

	command, rest := args[0], args[1:]
	switch command {
	case "version":
		fmt.Fprintln(out, version)
		return nil
	case "help", "-h", "--help":
		fmt.Fprint(out, usage)
		return nil
	}

	application, err := newApp(out)
	if err != nil {
		return err
	}

	switch command {
	case "serve":
		return application.serve(rest)
	case "zones":
		return application.zonesCmd(rest)
	case "structures":
		return application.structuresCmd(rest)
	case "readiness":
		return application.readinessCmd(rest)
	case "stages":
		return application.stagesCmd(rest)
	case "boxoffice":
		return application.boxOfficeCmd(rest)
	case "wall":
		return application.wallCmd(rest)
	case "export":
		return application.exportCmd(rest)
	case "overview":
		return application.overviewCmd(rest)
	default:
		fmt.Fprint(out, usage)
		return fmt.Errorf("unknown command %q: %w", command, errs.ErrInvalid)
	}
}

// newApp builds the service graph and loads the demo data set.
func newApp(out io.Writer) (*app, error) {
	st := store.New()
	now := time.Now
	if err := seed.Load(st); err != nil {
		return nil, err
	}
	con := construction.New(st, now)
	structures, err := seed.Structures(con)
	if err != nil {
		return nil, err
	}
	if err := seed.ShootDays(st, structures); err != nil {
		return nil, err
	}
	sch := schedule.New(st, now)
	box := boxoffice.New(st)
	rep := report.New(st, con, sch, box)

	return &app{
		store:        st,
		construction: con,
		schedule:     sch,
		boxOffice:    box,
		report:       rep,
		pipeline: pipeline.New(newJobHandler(con, rep), pipeline.Config{
			Workers:     2,
			MaxAttempts: 2,
			Budget:      30 * time.Second,
		}),
		now: now,
		out: out,
	}, nil
}

// newJobHandler builds the batch handler used by the pipeline endpoint.
func newJobHandler(con *construction.Service, rep *report.Service) pipeline.Handler {
	return pipeline.HandlerFunc(func(ctx context.Context, job pipeline.Job) error {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("job %s: %w", job.ID, err)
		}
		switch job.Kind {
		case "readiness":
			if _, err := rep.Readiness(job.Target); err != nil {
				return fmt.Errorf("job %s: %w", job.ID, err)
			}
			return nil
		case "progress":
			if _, err := con.Progress(job.Target); err != nil {
				return fmt.Errorf("job %s: %w", job.ID, err)
			}
			return nil
		case "ensure_ready":
			if err := con.EnsureReady(job.Target); err != nil {
				return fmt.Errorf("job %s: %w", job.ID, err)
			}
			return nil
		default:
			return fmt.Errorf("job %s: unknown kind %q: %w", job.ID, job.Kind, errs.ErrInvalid)
		}
	})
}

func (a *app) serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(a.out)
	addr := fs.String("addr", "127.0.0.1:8620", "listen address")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("serve: %w", errs.ErrInvalid)
	}

	logger := log.New(os.Stderr, "backlot ", log.LstdFlags)
	handler := api.NewServer(api.Deps{
		Store:        a.store,
		Construction: a.construction,
		Schedule:     a.schedule,
		BoxOffice:    a.boxOffice,
		Report:       a.report,
		Pipeline:     a.pipeline,
		Now:          a.now,
		Logger:       logger,
	})
	server := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		logger.Printf("listening on %s", *addr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(shutdownCtx)
	}
}

func (a *app) zonesCmd(args []string) error {
	fs := flag.NewFlagSet("zones", flag.ContinueOnError)
	fs.SetOutput(a.out)
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("zones: %w", errs.ErrInvalid)
	}
	progress, err := a.construction.ZoneProgress()
	if err != nil {
		return err
	}
	for _, zone := range progress {
		fmt.Fprintf(a.out,
			"%s\t%s\t规划 %d 栋 / %d ㎡\t已建 %d 栋 / %d ㎡\t已验收 %d 栋 / %d ㎡ (%d%%)\t待验收 %d 栋\n",
			zone.ZoneID, zone.Name,
			zone.PlannedStructures, zone.PlannedAreaSqm,
			zone.Structures, zone.BuiltAreaSqm,
			zone.AcceptedStructures, zone.AcceptedAreaSqm, zone.AcceptedAreaPercent,
			zone.PendingStructures)
	}
	return nil
}

func (a *app) structuresCmd(args []string) error {
	fs := flag.NewFlagSet("structures", flag.ContinueOnError)
	fs.SetOutput(a.out)
	zone := fs.String("zone", "", "zone id, empty for every zone")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("structures: %w", errs.ErrInvalid)
	}
	for _, structure := range a.construction.List(*zone) {
		fmt.Fprintf(a.out, "%s\t%s\t%s\t%d ㎡\t%d 层\t%s\taccepted=%t\n",
			structure.ID, structure.ZoneID, structure.Name,
			structure.AreaSqm, structure.Floors, structure.Status, structure.Accepted())
	}
	return nil
}

func (a *app) readinessCmd(args []string) error {
	fs := flag.NewFlagSet("readiness", flag.ContinueOnError)
	fs.SetOutput(a.out)
	day := fs.String("day", "", "shoot day id")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("readiness: %w", errs.ErrInvalid)
	}
	if *day == "" {
		return fmt.Errorf("readiness: -day is required: %w", errs.ErrInvalid)
	}
	readiness, err := a.report.Readiness(*day)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "%s\t%s\t场次 %d\t页数 %d\tready=%t\n",
		readiness.ShootDayID, readiness.Date, readiness.Scenes, readiness.Pages, readiness.Ready)
	for _, blocker := range readiness.Blockers {
		fmt.Fprintf(a.out, "  blocker: %s\n", blocker)
	}
	return nil
}

func (a *app) stagesCmd(args []string) error {
	fs := flag.NewFlagSet("stages", flag.ContinueOnError)
	fs.SetOutput(a.out)
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("stages: %w", errs.ErrInvalid)
	}
	for _, load := range a.report.StageLoads() {
		fmt.Fprintf(a.out, "%s\t%s\t档期 %d 条\t已订 %d 小时\t候补 %d 条\n",
			load.StageID, load.Name, load.Bookings, load.BookedHour, load.Waitlisted)
	}
	return nil
}

func (a *app) boxOfficeCmd(args []string) error {
	fs := flag.NewFlagSet("boxoffice", flag.ContinueOnError)
	fs.SetOutput(a.out)
	production := fs.String("production", seed.ProductionID, "production id")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("boxoffice: %w", errs.ErrInvalid)
	}
	summary, err := a.boxOffice.Summarize(*production)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "%s《%s》累计 %s（%d 天，正式上映 %d 天）\n",
		summary.ProductionID, summary.Title, summary.TotalLabel, summary.Days, summary.RegularDays)
	for _, total := range summary.RunningTotals {
		fmt.Fprintf(a.out, "  D%-2d %s\t%s\t单日 %d\t累计 %d\n",
			total.DayIndex, total.Date, total.Kind, total.Gross, total.Cumulative)
	}
	for _, milestone := range summary.Milestones {
		if milestone.Reached {
			fmt.Fprintf(a.out, "  里程碑 %s\t达成于 %s（第 %d 天，累计 %d）\n",
				milestone.Label, milestone.ReachedOn, milestone.DayIndex, milestone.CumulativeOn)
			continue
		}
		fmt.Fprintf(a.out, "  里程碑 %s\t未达成\n", milestone.Label)
	}
	return nil
}

func (a *app) wallCmd(args []string) error {
	fs := flag.NewFlagSet("wall", flag.ContinueOnError)
	fs.SetOutput(a.out)
	production := fs.String("production", seed.ProductionID, "production id")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("wall: %w", errs.ErrInvalid)
	}
	wall, err := a.report.Wall(*production)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "《%s》%s\n", wall.Title, wall.Headline)
	fmt.Fprintf(a.out, "累计 %s，已达成 %d 个里程碑，待达成 %d 个\n",
		wall.TotalLabel, len(wall.Reached), len(wall.Pending))
	return nil
}

func (a *app) exportCmd(args []string) error {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	fs.SetOutput(a.out)
	kind := fs.String("kind", "structures", "artefact: structures, callsheet or running-totals")
	target := fs.String("target", "", "zone id, shoot day id or production id")
	format := fs.String("format", "csv", "output format: json or csv")
	path := fs.String("out", "", "destination file")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("export: %w", errs.ErrInvalid)
	}
	if *target == "" || *path == "" {
		return fmt.Errorf("export: -target and -out are required: %w", errs.ErrInvalid)
	}
	encoding, err := exportx.ParseFormat(*format)
	if err != nil {
		return err
	}

	switch *kind {
	case "structures":
		err = a.report.ExportStructures(*target, encoding, *path)
	case "callsheet":
		err = a.report.ExportCallSheet(*target, encoding, *path)
	case "running-totals":
		err = a.report.ExportRunningTotals(*target, encoding, *path)
	default:
		return fmt.Errorf("export: unknown kind %q: %w", *kind, errs.ErrInvalid)
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "written %s\n", *path)
	return nil
}

func (a *app) overviewCmd(args []string) error {
	fs := flag.NewFlagSet("overview", flag.ContinueOnError)
	fs.SetOutput(a.out)
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("overview: %w", errs.ErrInvalid)
	}
	overview, err := a.report.Overview()
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "片区 %d 个，摄影棚 %d 个，实景建筑 %d 栋\n",
		overview.Zones, overview.Stages, overview.Structures)
	fmt.Fprintf(a.out, "规划 %d ㎡ / %d 栋，已建 %d ㎡，已验收 %d ㎡（%d%%），待验收 %d 栋\n",
		overview.PlannedAreaSqm, overview.PlannedStructures, overview.BuiltAreaSqm,
		overview.AcceptedAreaSqm, overview.AcceptedAreaPercent, overview.PendingStructures)
	fmt.Fprintf(a.out, "档期 %d 条，候补 %d 条，拍摄日 %d 天\n",
		overview.Bookings, overview.Waitlisted, overview.ShootDays)

	summary, err := a.boxOffice.Summarize(seed.ProductionID)
	if err != nil {
		return err
	}
	labels := make([]string, 0, len(summary.Milestones))
	for _, milestone := range summary.ReachedMilestones() {
		labels = append(labels, milestone.Label)
	}
	fmt.Fprintf(a.out, "《%s》累计 %s，已达成里程碑: %s\n",
		summary.Title, summary.TotalLabel, strings.Join(labels, " / "))
	if len(labels) == 0 {
		fmt.Fprintln(a.out, "《"+summary.Title+"》尚未达成任何里程碑")
	}
	return nil
}
