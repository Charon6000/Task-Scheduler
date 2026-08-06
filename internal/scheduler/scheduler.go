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

func CalcNextRun(jobCron string, nextRun time.Time) (time.Time, error) {
	schedule, err := cronParser.Parse(jobCron)
	if err != nil {
		return time.Now(), err
	}

	return schedule.Next(nextRun), nil
}
