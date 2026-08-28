package job

import (
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/mieru"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

type mieruJobService interface {
	DesiredMieruInstances() ([]mieru.InstanceConfig, error)
	AddTraffic([]*xray.Traffic, []*xray.ClientTraffic) (bool, bool, error)
	RefreshLocalOnlineClients([]string, []string)
}

type mieruJobManager interface {
	Reconcile([]mieru.InstanceConfig) error
	CollectTraffic() ([]mieru.TrafficDelta, []string)
}

type MieruJob struct {
	service mieruJobService
	manager mieruJobManager
}

func NewMieruJob() *MieruJob {
	return newMieruJob(&service.InboundService{}, mieru.GetManager())
}

func newMieruJob(inboundService mieruJobService, manager mieruJobManager) *MieruJob {
	return &MieruJob{service: inboundService, manager: manager}
}

func (j *MieruJob) Run() {
	desired, err := j.service.DesiredMieruInstances()
	if err != nil {
		logger.Warning("mieru job: get desired instances failed:", err)
		return
	}
	if err := j.manager.Reconcile(desired); err != nil {
		logger.Warning("mieru job: reconcile failed:", err)
		return
	}
	j.collect(desired)
}

func (j *MieruJob) Flush() {
	desired, err := j.service.DesiredMieruInstances()
	if err != nil {
		logger.Warning("mieru job: get desired instances for flush failed:", err)
		return
	}
	j.collect(desired)
}

func (j *MieruJob) collect(desired []mieru.InstanceConfig) {
	activeTags := make([]string, 0, len(desired))
	for _, config := range desired {
		activeTags = append(activeTags, config.Tag)
	}
	deltas, onlineEmails := j.manager.CollectTraffic()
	clientTraffics := make([]*xray.ClientTraffic, 0, len(deltas))
	for _, delta := range deltas {
		clientTraffics = append(clientTraffics, &xray.ClientTraffic{
			Email: delta.Email,
			Up:    delta.Up,
			Down:  delta.Down,
		})
	}
	if len(clientTraffics) > 0 {
		if _, _, err := j.service.AddTraffic(nil, clientTraffics); err != nil {
			logger.Warning("mieru job: add traffic failed:", err)
		}
	}
	j.service.RefreshLocalOnlineClients(onlineEmails, activeTags)
}
