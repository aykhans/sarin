package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"go.aykhans.me/sarin/internal/config"
	"go.aykhans.me/sarin/internal/helpers"
	"go.aykhans.me/sarin/internal/sarin"
	"go.aykhans.me/sarin/internal/types"
	"go.aykhans.me/sarin/internal/version"
)

func main() {
	os.Exit(run())
}

func run() int {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopCtrl := sarin.NewStopController(cancel)
	go stopCtrl.ListenSignals()

	combinedConfig, err := config.ReadAllConfigs(ctx)
	switch {
	case errors.Is(err, flag.ErrHelp):
		return exitStatus(config.PrintHelp(os.Stdout))
	case errors.Is(err, config.ErrVersion):
		return exitStatus(config.PrintVersion(os.Stdout))
	case ctx.Err() != nil:
		return stopCtrl.SignalExitStatus()
	case err != nil:
		return exitStatus(err)
	}

	combinedConfig.SetDefaults()

	if *combinedConfig.ShowConfig {
		// Printing has nothing to clean up, so a signal may kill it even mid-write to a stuck terminal.
		signal.Reset(syscall.SIGINT, syscall.SIGTERM)
		return exitStatus(combinedConfig.Print())
	}

	validateErr := combinedConfig.Validate()
	luaSources, jsSources, scriptErr := combinedConfig.LoadScripts(ctx)
	// A stop aborts script fetches, so the errors they left are not reported.
	if ctx.Err() != nil {
		return stopCtrl.SignalExitStatus()
	}
	if err := errors.Join(validateErr, scriptErr); err != nil {
		return exitStatus(err)
	}

	srn, err := sarin.NewSarin(
		ctx,
		combinedConfig.Methods, combinedConfig.URL, *combinedConfig.Timeout,
		*combinedConfig.Concurrency, combinedConfig.Requests, combinedConfig.Duration,
		*combinedConfig.Progress == config.ConfigProgressTypeBar, *combinedConfig.Insecure, *combinedConfig.MaxResponseBody,
		combinedConfig.Params, combinedConfig.Headers,
		combinedConfig.Cookies, combinedConfig.Bodies, combinedConfig.Proxies, combinedConfig.Values,
		*combinedConfig.Output != config.ConfigOutputTypeNone,
		*combinedConfig.DryRun, *combinedConfig.LogLevel, *combinedConfig.LogFile,
		luaSources, jsSources,
	)
	if ctx.Err() != nil {
		return stopCtrl.SignalExitStatus()
	}
	if err != nil {
		return exitStatus(err)
	}

	// A stop during the run still prints the results, so it ends with status 0.
	runErr := srn.Start(stopCtrl)
	if _, ok := errors.AsType[sarin.LogWriteError](runErr); runErr != nil && !ok {
		return exitStatus(runErr)
	}

	var outputErr error
	switch *combinedConfig.Output {
	case config.ConfigOutputTypeNone:
	case config.ConfigOutputTypeJSON:
		outputErr = srn.GetResponses().PrintJSON()
	case config.ConfigOutputTypeYAML:
		outputErr = srn.GetResponses().PrintYAML()
	default:
		outputErr = srn.GetResponses().PrintTable()
	}
	// A failed log write still lets the run finish, so it is reported after the results.
	return exitStatus(errors.Join(runErr, outputErr))
}

// exitStatus reports err on stderr and returns the status to exit with, 0 for a nil err.
func exitStatus(err error) int {
	if err == nil {
		return 0
	}

	for _, diagnostic := range diagnostics(err) {
		printDiagnostic(diagnostic)
	}

	if _, ok := errors.AsType[types.UsageError](err); ok {
		fmt.Fprintf(os.Stderr, "Try '%s -h' for more information.\n", version.ProgramName)
		return 2
	}
	return 1
}

// diagnostics splits errors.Join trees, so each error gets a line of its own.
func diagnostics(err error) []error {
	joined, ok := err.(interface{ Unwrap() []error })
	if !ok {
		return []error{err}
	}

	var leaves []error
	for _, inner := range joined.Unwrap() {
		leaves = append(leaves, diagnostics(inner)...)
	}
	return leaves
}

// printDiagnostic writes one line in the GNU form, "sarin: message" or "sarin:file:line: message".
func printDiagnostic(err error) {
	if fileErr, ok := errors.AsType[types.FileError](err); ok && fileErr.Line > 0 {
		fmt.Fprintf(os.Stderr, "%s:%s:%d: %s\n", version.ProgramName, helpers.SingleLine(fileErr.Path), fileErr.Line, helpers.SingleLine(fileErr.Err.Error()))
		return
	}
	fmt.Fprintf(os.Stderr, "%s: %s\n", version.ProgramName, helpers.SingleLine(err.Error()))
}
