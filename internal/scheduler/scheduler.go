package scheduler

import (
	"time"

	"github.com/robfig/cron/v3"
)

var cronParser = cron.NewParser(
	cron.Minute |
		cron.Hour |
		cron.Dom |
		cron.Month |
		cron.Dow,
)

// CalcNextRun returns the first moment strictly after from that matches the
// five field cron expression jobCron (minute, hour, day of month, month, day of
// week). The expression is evaluated in the location of from.
func CalcNextRun(jobCron string, nextRun time.Time) (time.Time, error) {
	schedule, err := cronParser.Parse(jobCron)
	if err != nil {
		return time.Now(), err
	}

	return schedule.Next(nextRun), nil
}
