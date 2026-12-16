package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"charm.land/lipgloss/v2"
	"go.aykhans.me/sarin/internal/config"
	"go.aykhans.me/sarin/internal/sarin"
	"go.aykhans.me/sarin/internal/types"
	utilsErr "go.aykhans.me/utils/errors"
)

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	stopCtrl := sarin.NewStopController(cancel)
	go stopCtrl.ListenSignals()

	combinedConfig := config.ReadAllConfigs(ctx)
	if ctx.Err() != nil {
		return
	}

	combinedConfig.SetDefaults()

	if *combinedConfig.ShowConfig {
		// Printing has nothing to clean up, so a signal may kill it even mid-write to a stuck terminal.
		signal.Reset(syscall.SIGINT, syscall.SIGTERM)
		_ = utilsErr.MustHandle(combinedConfig.Print(),
			utilsErr.OnType(func(err types.ConfigPrintError) error {
				fmt.Fprint(os.Stderr, lipgloss.Sprintln(config.StyleRed.Render("[CONFIG] ")+err.Error()))
				os.Exit(1)
				return nil
			}),
		)
		return
	}

	_ = utilsErr.MustHandle(combinedConfig.Validate(ctx),
		utilsErr.OnType(func(err types.FieldValidationErrors) error {
			for _, fieldErr := range err.Errors {
				if fieldErr.Value == "" {
					fmt.Fprint(os.Stderr, lipgloss.Sprintln(
						config.StyleYellow.Render(fmt.Sprintf("[VALIDATION] Field '%s': ", fieldErr.Field))+fieldErr.Err.Error(),
					))
				} else {
					fmt.Fprint(os.Stderr, lipgloss.Sprintln(
						config.StyleYellow.Render(fmt.Sprintf("[VALIDATION] Field '%s' (%s): ", fieldErr.Field, fieldErr.Value))+fieldErr.Err.Error(),
					))
				}
			}
			os.Exit(1)
			return nil
		}),
	)
	if ctx.Err() != nil {
		return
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
		combinedConfig.Lua, combinedConfig.Js,
	)
	if ctx.Err() != nil {
		return
	}
	_ = utilsErr.MustHandle(err,
		utilsErr.OnType(func(err types.ProxyDialError) error {
			fmt.Fprint(os.Stderr, lipgloss.Sprintln(config.StyleRed.Render("[PROXY] ")+err.Error()))
			os.Exit(1)
			return nil
		}),
		utilsErr.OnSentinel(types.ErrScriptEmpty, func(err error) error {
			fmt.Fprint(os.Stderr, lipgloss.Sprintln(config.StyleRed.Render("[SCRIPT] ")+err.Error()))
			os.Exit(1)
			return nil
		}),
		utilsErr.OnType(func(err types.ScriptLoadError) error {
			fmt.Fprint(os.Stderr, lipgloss.Sprintln(config.StyleRed.Render("[SCRIPT] ")+err.Error()))
			os.Exit(1)
			return nil
		}),
	)

	srn.Start(stopCtrl)

	switch *combinedConfig.Output {
	case config.ConfigOutputTypeNone:
		return
	case config.ConfigOutputTypeJSON:
		srn.GetResponses().PrintJSON()
	case config.ConfigOutputTypeYAML:
		srn.GetResponses().PrintYAML()
	default:
		srn.GetResponses().PrintTable()
	}
}
