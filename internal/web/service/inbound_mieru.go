package service

import (
	"errors"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/mieru"
)

func (s *InboundService) DesiredMieruInstances() ([]mieru.InstanceConfig, error) {
	db := database.GetDB()
	var inbounds []*model.Inbound
	if err := db.Model(model.Inbound{}).
		Where("protocol = ? AND enable = ? AND node_id IS NULL", model.Mieru, true).
		Find(&inbounds).Error; err != nil {
		return nil, err
	}

	desired := make([]mieru.InstanceConfig, 0, len(inbounds))
	for _, inbound := range inbounds {
		runtimeInbound, err := s.buildInboundForLocalRuntime(db, inbound)
		if err != nil {
			return nil, err
		}
		config, err := mieru.ParseInbound(runtimeInbound)
		if errors.Is(err, mieru.ErrNoUsers) {
			continue
		}
		if err != nil {
			return nil, err
		}
		desired = append(desired, config)
	}
	return desired, nil
}
