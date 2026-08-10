package job

import (
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

var compactClientDestinationTraffic = func() error {
	return service.CompactClientDestinationTraffic(time.Now().UTC())
}

type ClientDestinationCompactionJob struct{}

func NewClientDestinationCompactionJob() *ClientDestinationCompactionJob {
	return &ClientDestinationCompactionJob{}
}

func (j *ClientDestinationCompactionJob) Run() {
	if err := compactClientDestinationTraffic(); err != nil {
		service.DefaultDestinationTrafficCollector().RecordCompactionFailure()
		logger.Warning("compact client destination traffic failed:", err)
	}
}
