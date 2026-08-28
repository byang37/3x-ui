package service

import (
	"context"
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

func (s *InboundService) resetMieruClientTraffic(email string) {
	var inbounds []*model.Inbound
	if err := database.GetDB().Model(model.Inbound{}).
		Where("protocol = ? AND node_id IS NULL", model.Mieru).
		Find(&inbounds).Error; err != nil {
		return
	}
	for _, inbound := range inbounds {
		clients, err := s.GetClients(inbound)
		if err != nil {
			continue
		}
		found := false
		for _, client := range clients {
			if client.Email == email {
				found = true
				break
			}
		}
		if !found {
			continue
		}
		if rt, err := s.runtimeFor(inbound); err == nil {
			_ = rt.ResetClientTraffic(context.Background(), inbound, email)
		}
	}
}
