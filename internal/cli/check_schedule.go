package cli

import (
	"errors"
	"flag"

	"github.com/lelianto/dbraft/internal/scheduler"
)

func checkSchedule(args []string) error {
	flags := flag.NewFlagSet("check-schedule", flag.ContinueOnError)
	cron := flags.String("cron", "", "five- or six-field cron expression")
	interval := flags.String("interval", "", "Go duration between backups")
	zone := flags.String("timezone", "", "IANA timezone for cron")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || (*cron == "" && *interval == "") {
		return errors.New("check-schedule requires a cron expression or interval")
	}
	_, err := scheduler.Parse(*cron, *interval, *zone)
	return err
}
