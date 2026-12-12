// Command simhost runs one of this repository's real scheduling policies
// (FluidServe, PolyServe, Llumnix load-balance or slo, ...) under simulated time
// and talks to a discrete-event simulator over stdin/stdout, one JSON object per
// line in each direction. See README.md in this directory for the protocol and
// for the gateway behaviour the simulator has to reproduce around it.
//
// It accepts exactly the scheduler's own flags (cmd/config), so an arm is
// configured by pasting the deployed scheduler's command line, plus a few
// --sim-* flags.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/pflag"
	"k8s.io/klog/v2"

	"llumnix/cmd/config"
	"llumnix/cmd/scheduler/app/options"
	"llumnix/pkg/scheduler/policy"
)

func main() {
	klog.InitFlags(nil)
	cfg, opts, err := parseArgs(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "simhost:", err)
		os.Exit(2)
	}
	if !opts.verbose {
		klog.LogToStderr(false)
		klog.SetOutput(io.Discard)
	}
	h, err := newHost(cfg, opts.epochMs, opts.pullPhaseMs, opts.seed)
	if err != nil {
		fmt.Fprintln(os.Stderr, "simhost:", err)
		os.Exit(1)
	}
	closeDebug := installProgressDebug()
	stopProfile := installCPUProfile()
	err = serve(h, os.Stdin, os.Stdout)
	closeDebug()
	stopProfile()
	// The decision trace (--fluidserve-traj-trace-file) is buffered; write
	// out what it holds before exiting either way.
	policy.FlushTrajTraces()
	if err != nil {
		fmt.Fprintln(os.Stderr, "simhost:", err)
		os.Exit(1)
	}
	if cfg.FluidserveProgressSource == "report" && h.progressOps == 0 {
		// On stderr directly: the policy's own klog warning is discarded
		// unless --sim-log. Decisions are not affected by this message.
		fmt.Fprintln(os.Stderr, "simhost: WARNING: --fluidserve-progress-source=report but no progress op "+
			"was received (simulator run without BLIS_POLICY_PROGRESS=1?); every decision used the estimate")
	}
}

type simOptions struct {
	seed         int64
	epochMs      int64
	pullPhaseMs  int64
	profilingDir string
	verbose      bool
}

// parseArgs parses the scheduler's own flags plus the --sim-* flags. The
// scheduler flags go through the same SchedulerConfig.AddFlags and extra-args
// handling the scheduler binary uses, so a deployed command line means the
// same thing here.
func parseArgs(args []string) (*options.SchedulerConfig, simOptions, error) {
	cfg := &options.SchedulerConfig{}
	var o simOptions
	fs := pflag.NewFlagSet("simhost", pflag.ContinueOnError)
	cfg.AddFlags(fs) // also adds the klog flags registered on flag.CommandLine

	fs.Int64Var(&o.seed, "sim-seed", 1,
		"seed for the order in which Llumnix's selectors visit instances and for the top-K pick "+
			"(production breaks those ties with Go map order and the global math/rand)")
	fs.Int64Var(&o.epochMs, "sim-epoch-ms", 1_700_000_000_000,
		"added to every simulated time before the policy sees it; the decision code treats 0 as unset")
	fs.Int64Var(&o.pullPhaseMs, "sim-pull-phase-ms", 0,
		"CMS status pulls happen at sim-pull-phase-ms + k * cms-pull-status-interval-ms")
	fs.StringVar(&o.profilingDir, "sim-profiling-dir", "",
		"if set, profile paths that start with /profiling/ (as in the deployed command line) "+
			"are read from this directory instead, e.g. deploy/profiling/llama31-70b-b200-tp2")
	fs.BoolVar(&o.verbose, "sim-log", false,
		"keep the scheduler's klog output on stderr (off: discarded, since info logs are written per decision)")

	args, err := expandArgsFiles(args)
	if err != nil {
		return nil, o, err
	}
	if err := fs.Parse(args); err != nil {
		return nil, o, err
	}
	config.ParseLlumnixExtraArgs(fs, cfg.ExtraArgs)
	if o.profilingDir != "" {
		remapProfilingPaths(cfg, o.profilingDir)
	}
	return cfg, o, nil
}

// expandArgsFiles replaces every argument of the form @path with the flags
// written in that file: whitespace-separated, one or more per line, with lines
// starting with # ignored. testdata/*.args hold the deployed arms in this form.
func expandArgsFiles(args []string) ([]string, error) {
	out := make([]string, 0, len(args))
	for _, a := range args {
		if !strings.HasPrefix(a, "@") {
			out = append(out, a)
			continue
		}
		b, err := os.ReadFile(a[1:])
		if err != nil {
			return nil, err
		}
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			out = append(out, strings.Fields(line)...)
		}
	}
	return out, nil
}

// remapProfilingPaths rewrites the deployed /profiling/... paths to dir.
func remapProfilingPaths(cfg *options.SchedulerConfig, dir string) {
	dir = strings.TrimRight(dir, "/")
	for _, p := range []*string{
		&cfg.TtftProfilingDataPath, &cfg.TpotProfilingDataPath, &cfg.FluidserveProfilePath,
	} {
		if strings.HasPrefix(*p, "/profiling/") {
			*p = dir + "/" + strings.TrimPrefix(*p, "/profiling/")
		}
	}
}

// serve reads one message per line and writes one reply per line, flushing
// after each so the simulator can wait for the reply before its next event.
func serve(h *host, in io.Reader, out io.Writer) error {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 1<<20), 256<<20) // prompts carry token ids
	w := bufio.NewWriter(out)
	enc := json.NewEncoder(w)
	for sc.Scan() {
		line := sc.Bytes()
		if len(strings.TrimSpace(string(line))) == 0 {
			continue
		}
		if err := enc.Encode(h.handle(line)); err != nil {
			return err
		}
		if err := w.Flush(); err != nil {
			return err
		}
	}
	return sc.Err()
}
