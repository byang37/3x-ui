package job

import (
	"errors"
	"time"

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
	Generation() uint64
	ReconcileAt([]mieru.InstanceConfig, uint64) error
	CollectTraffic() ([]mieru.TrafficDelta, []string)
	CollectDestinations() []mieru.DestinationObservation
}

type observedDestinationTrafficCollector interface {
	CollectObserved([]service.DestinationObservation, []*xray.ClientTraffic, time.Time) error
}

type MieruJob struct {
	service              mieruJobService
	manager              mieruJobManager
	destinationCollector observedDestinationTrafficCollector
}

func NewMieruJob() *MieruJob {
	return newMieruJob(&service.InboundService{}, mieru.GetManager(), service.DefaultDestinationTrafficCollector())
}

func newMieruJob(inboundService mieruJobService, manager mieruJobManager, destinationCollector observedDestinationTrafficCollector) *MieruJob {
	return &MieruJob{service: inboundService, manager: manager, destinationCollector: destinationCollector}
}

func (j *MieruJob) Run() {
	generation := j.manager.Generation()
	desired, err := j.service.DesiredMieruInstances()
	if err != nil {
		logger.Warning("mieru job: get desired instances failed:", err)
		return
	}
	if err := j.manager.ReconcileAt(desired, generation); err != nil {
		if errors.Is(err, mieru.ErrStaleReconcile) {
			return
		}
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
			Email:     delta.Email,
			InboundId: delta.InboundID,
			Up:        delta.Up,
			Down:      delta.Down,
		})
	}
	destinations := j.manager.CollectDestinations()
	observations := make([]service.DestinationObservation, 0, len(destinations))
	for _, destination := range destinations {
		observations = append(observations, service.DestinationObservation{
			At:         destination.At,
			Email:      destination.Email,
			InboundTag: destination.Tag,
			Target:     destination.Target,
			TargetType: destination.TargetType,
		})
	}
	if j.destinationCollector != nil {
		if err := j.destinationCollector.CollectObserved(observations, clientTraffics, time.Now().UTC()); err != nil {
			logger.Warning("mieru job: collect destination traffic failed:", err)
		}
	}
	if len(clientTraffics) > 0 {
		if _, _, err := j.service.AddTraffic(nil, clientTraffics); err != nil {
			logger.Warning("mieru job: add traffic failed:", err)
		}
	}
	j.service.RefreshLocalOnlineClients(onlineEmails, activeTags)
}
