package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

func TestClientDestinationsEndpointReturnsOnlyRequestedClient(t *testing.T) {
	newHostTestDB(t)
	client := model.ClientRecord{Email: "alice"}
	other := model.ClientRecord{Email: "bob"}
	if err := database.GetDB().Create(&client).Error; err != nil {
		t.Fatalf("create client: %v", err)
	}
	if err := database.GetDB().Create(&other).Error; err != nil {
		t.Fatalf("create other client: %v", err)
	}
	for _, row := range []model.ClientDestinationTraffic{
		{ClientID: client.Id, BucketStart: time.Now().Add(-time.Hour).Unix(), Granularity: model.DestinationGranularityFiveMinute, Target: "alice.example", TargetType: model.DestinationTypeDomain, ActualUp: 10},
		{ClientID: other.Id, BucketStart: time.Now().Add(-time.Hour).Unix(), Granularity: model.DestinationGranularityFiveMinute, Target: "bob.example", TargetType: model.DestinationTypeDomain, ActualUp: 99},
	} {
		if err := database.GetDB().Create(&row).Error; err != nil {
			t.Fatalf("create destination row: %v", err)
		}
	}

	engine := gin.New()
	NewClientController(engine.Group("/panel/api/clients"))
	envelope := doHostReq(t, engine, http.MethodGet, fmt.Sprintf("/panel/api/clients/%d/destinations?range=24h", client.Id), nil)
	if !envelope.Success {
		t.Fatalf("endpoint failed: %s", envelope.Msg)
	}
	var page service.ClientDestinationPage
	if err := json.Unmarshal(envelope.Obj, &page); err != nil {
		t.Fatalf("decode destination page: %v", err)
	}
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].Target != "alice.example" {
		t.Fatalf("destination page = %+v", page)
	}
}

func TestClientDestinationsEndpointRejectsInvalidOrMissingClient(t *testing.T) {
	newHostTestDB(t)
	engine := gin.New()
	NewClientController(engine.Group("/panel/api/clients"))
	for _, path := range []string{
		"/panel/api/clients/not-a-number/destinations",
		"/panel/api/clients/999999/destinations",
	} {
		envelope := doHostReq(t, engine, http.MethodGet, path, nil)
		if envelope.Success {
			t.Fatalf("%s unexpectedly succeeded", path)
		}
	}
}
