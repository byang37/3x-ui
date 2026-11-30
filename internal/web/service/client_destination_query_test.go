package service

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestQueryClientDestinationsSelectsMixedTiersAndUnfilteredSummary(t *testing.T) {
	db := openDestinationCollectorTestDB(t)
	now := time.Date(2026, 8, 10, 12, 0, 0, 0, time.UTC)
	clientID, inboundIDs := seedDestinationClient(t, db, "alice", model.Inbound{Tag: "in-a", TrafficMultiplier: 1})
	inboundID := inboundIDs[0]
	rows := []model.ClientDestinationTraffic{
		newQueryDestinationRow(clientID, inboundID, now.Add(-time.Hour), model.DestinationGranularityFiveMinute, "a.example", model.DestinationTypeDomain, 100, 20, 2),
		newQueryDestinationRow(clientID, inboundID, now.Add(-2*time.Hour), model.DestinationGranularityFiveMinute, "203.0.113.7", model.DestinationTypeIP, 50, 10, 1),
		newQueryDestinationRow(clientID, inboundID, now.Add(-2*24*time.Hour), model.DestinationGranularityHour, "a.example", model.DestinationTypeDomain, 30, 6, 3),
		newQueryDestinationRow(clientID, inboundID, now.Add(-8*24*time.Hour), model.DestinationGranularityDay, "", model.DestinationTypeUnknown, 20, 4, 1),
		newQueryDestinationRow(clientID, inboundID, now.Add(-31*24*time.Hour), model.DestinationGranularityDay, "expired.example", model.DestinationTypeDomain, 999, 999, 9),
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatalf("seed query rows: %v", err)
	}
	status := ClientDestinationCollectorStatus{Configured: true, Available: true}

	page24, err := queryClientDestinations(db, clientID, ClientDestinationQuery{Range: "24h"}, now, status)
	if err != nil {
		t.Fatalf("query 24h: %v", err)
	}
	if page24.Total != 2 || len(page24.Items) != 2 || page24.Items[0].Target != "a.example" || page24.Items[0].ActualUp != 100 {
		t.Fatalf("24h page = %+v", page24)
	}
	if len(page24.Granularities) != 1 || page24.Granularities[0] != model.DestinationGranularityFiveMinute {
		t.Fatalf("24h granularities = %v", page24.Granularities)
	}
	if math.Abs(page24.Summary.DomainConnectionRate-2.0/3.0) > 0.0001 || math.Abs(page24.Summary.DomainByteRate-120.0/180.0) > 0.0001 {
		t.Fatalf("24h recognition summary = %+v", page24.Summary)
	}

	page7, err := queryClientDestinations(db, clientID, ClientDestinationQuery{Range: "7d", Type: model.DestinationTypeDomain, Search: "A.EXAMPLE"}, now, status)
	if err != nil {
		t.Fatalf("query 7d: %v", err)
	}
	if page7.Total != 1 || len(page7.Items) != 1 || page7.Items[0].ActualUp != 130 {
		t.Fatalf("7d filtered page = %+v", page7)
	}
	if page7.Summary.ActualUp != 180 || page7.Summary.AttributedActual != 216 || page7.Summary.UnknownActual != 0 {
		t.Fatalf("7d summary must ignore row filters: %+v", page7.Summary)
	}

	page30, err := queryClientDestinations(db, clientID, ClientDestinationQuery{Range: "30d", Sort: "connections", Order: "asc", PageSize: 1, Page: 2}, now, status)
	if err != nil {
		t.Fatalf("query 30d: %v", err)
	}
	if page30.Total != 3 || len(page30.Items) != 1 || page30.Page != 2 || page30.PageSize != 1 {
		t.Fatalf("30d pagination = %+v", page30)
	}
	if page30.Summary.UnknownActual != 24 || page30.Summary.AttributedActual != 216 || !page30.Approximate || !page30.Collector.Configured {
		t.Fatalf("30d summary/status = %+v", page30)
	}
}

func TestQueryClientDestinationsRejectsInvalidParameters(t *testing.T) {
	db := openDestinationCollectorTestDB(t)
	now := time.Now().UTC()
	invalid := []ClientDestinationQuery{
		{Range: "1h"},
		{Type: "host"},
		{Sort: "sql"},
		{Order: "sideways"},
		{Search: strings.Repeat("a", 254)},
	}
	for _, query := range invalid {
		if _, err := queryClientDestinations(db, 1, query, now, ClientDestinationCollectorStatus{}); err == nil {
			t.Errorf("query %+v was accepted", query)
		}
	}
}

func newQueryDestinationRow(clientID, inboundID int, at time.Time, granularity, target, targetType string, actualUp, actualDown, connections int64) model.ClientDestinationTraffic {
	return model.ClientDestinationTraffic{
		ClientID: clientID, InboundID: &inboundID, InboundKey: inboundID,
		BucketStart: at.Unix(), Granularity: granularity, Target: target, TargetType: targetType,
		ActualUp: actualUp, ActualDown: actualDown, BilledUp: actualUp * 2, BilledDown: actualDown * 2,
		ConnectionCount: connections, LastSeen: at.Unix(),
	}
}

func TestQueryClientDestinationsAllColumnSorts(t *testing.T) {
	db := openDestinationCollectorTestDB(t)
	now := time.Now().UTC()
	clientID, ids := seedDestinationClient(t, db, "sort-client", model.Inbound{Tag: "sort-in", TrafficMultiplier: 1})
	rows := []model.ClientDestinationTraffic{
		newQueryDestinationRow(clientID, ids[0], now.Add(-time.Hour), model.DestinationGranularityFiveMinute, "a.example", "domain", 10, 90, 2),
		newQueryDestinationRow(clientID, ids[0], now.Add(-2*time.Hour), model.DestinationGranularityFiveMinute, "z.example", "ip", 40, 20, 5),
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ key, first string }{
		{"target", "a.example"}, {"targetType", "a.example"}, {"actualUp", "a.example"},
		{"actualDown", "z.example"}, {"actual", "z.example"}, {"billed", "z.example"},
		{"connections", "a.example"}, {"lastSeen", "z.example"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			for _, order := range []string{"asc", "desc"} {
				page, err := queryClientDestinations(db, clientID, ClientDestinationQuery{Sort: tc.key, Order: order, PageSize: 1}, now, ClientDestinationCollectorStatus{})
				if err != nil {
					t.Fatal(err)
				}
				want := tc.first
				if order == "desc" {
					if want == "a.example" {
						want = "z.example"
					} else {
						want = "a.example"
					}
				}
				if len(page.Items) != 1 || page.Items[0].Target != want {
					t.Fatalf("%s: got %+v, want %s", order, page.Items, want)
				}
			}
		})
	}
}
