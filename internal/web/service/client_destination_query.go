package service

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"

	"gorm.io/gorm"
)

const (
	DestinationRange24Hours    = "24h"
	DestinationRange7Days      = "7d"
	DestinationRange30Days     = "30d"
	DestinationTypeAll         = "all"
	DestinationSortActual      = "actual"
	DestinationSortBilled      = "billed"
	DestinationSortConnections = "connections"
	DestinationSortLastSeen    = "lastSeen"
	DestinationSortTarget      = "target"
	DestinationSortTargetType  = "targetType"
	DestinationSortActualUp    = "actualUp"
	DestinationSortActualDown  = "actualDown"
	DestinationOrderAscending  = "asc"
	DestinationOrderDescending = "desc"

	defaultDestinationPageSize = 20
	maxDestinationPageSize     = 100
	maxDestinationSearchLength = 253
)

type ClientDestinationQuery struct {
	Range    string `form:"range"`
	Type     string `form:"type"`
	Search   string `form:"search"`
	Sort     string `form:"sort"`
	Order    string `form:"order"`
	Page     int    `form:"page"`
	PageSize int    `form:"pageSize"`
}

type ClientDestinationItem struct {
	Target          string `json:"target" gorm:"column:target"`
	TargetType      string `json:"targetType" gorm:"column:target_type"`
	ActualUp        int64  `json:"actualUp" gorm:"column:actual_up"`
	ActualDown      int64  `json:"actualDown" gorm:"column:actual_down"`
	BilledUp        int64  `json:"billedUp" gorm:"column:billed_up"`
	BilledDown      int64  `json:"billedDown" gorm:"column:billed_down"`
	ConnectionCount int64  `json:"connectionCount" gorm:"column:connection_count"`
	LastSeen        int64  `json:"lastSeen" gorm:"column:last_seen"`
}

type ClientDestinationSummary struct {
	ActualUp             int64   `json:"actualUp" gorm:"column:actual_up"`
	ActualDown           int64   `json:"actualDown" gorm:"column:actual_down"`
	BilledUp             int64   `json:"billedUp" gorm:"column:billed_up"`
	BilledDown           int64   `json:"billedDown" gorm:"column:billed_down"`
	AttributedActual     int64   `json:"attributedActual" gorm:"column:attributed_actual"`
	UnknownActual        int64   `json:"unknownActual" gorm:"column:unknown_actual"`
	DomainConnectionRate float64 `json:"domainConnectionRate" gorm:"-"`
	DomainByteRate       float64 `json:"domainByteRate" gorm:"-"`
	DomainConnections    int64   `json:"-" gorm:"column:domain_connections"`
	TotalConnections     int64   `json:"-" gorm:"column:total_connections"`
	DomainActual         int64   `json:"-" gorm:"column:domain_actual"`
}

type ClientDestinationPage struct {
	Items         []ClientDestinationItem          `json:"items"`
	Total         int64                            `json:"total"`
	Page          int                              `json:"page"`
	PageSize      int                              `json:"pageSize"`
	Range         string                           `json:"range"`
	Granularities []string                         `json:"granularities"`
	Approximate   bool                             `json:"approximate"`
	Summary       ClientDestinationSummary         `json:"summary"`
	Collector     ClientDestinationCollectorStatus `json:"collector"`
}

func QueryClientDestinations(clientID int, query ClientDestinationQuery) (*ClientDestinationPage, error) {
	return queryClientDestinations(
		database.GetDB(),
		clientID,
		query,
		time.Now().UTC(),
		DefaultDestinationTrafficCollector().Status(),
	)
}

func queryClientDestinations(db *gorm.DB, clientID int, query ClientDestinationQuery, now time.Time, status ClientDestinationCollectorStatus) (*ClientDestinationPage, error) {
	if db == nil {
		return nil, errors.New("database is not initialized")
	}
	if clientID <= 0 {
		return nil, errors.New("clientId must be a positive integer")
	}
	query, err := normalizeClientDestinationQuery(query)
	if err != nil {
		return nil, err
	}

	base := clientDestinationRangeDB(db, clientID, query.Range, now.UTC())
	var summary ClientDestinationSummary
	if err := base.Select(`
		COALESCE(SUM(actual_up), 0) AS actual_up,
		COALESCE(SUM(actual_down), 0) AS actual_down,
		COALESCE(SUM(billed_up), 0) AS billed_up,
		COALESCE(SUM(billed_down), 0) AS billed_down,
		COALESCE(SUM(CASE WHEN target_type <> ? THEN actual_up + actual_down ELSE 0 END), 0) AS attributed_actual,
		COALESCE(SUM(CASE WHEN target_type = ? THEN actual_up + actual_down ELSE 0 END), 0) AS unknown_actual,
		COALESCE(SUM(CASE WHEN target_type = ? THEN connection_count ELSE 0 END), 0) AS domain_connections,
		COALESCE(SUM(connection_count), 0) AS total_connections,
		COALESCE(SUM(CASE WHEN target_type = ? THEN actual_up + actual_down ELSE 0 END), 0) AS domain_actual`,
		model.DestinationTypeUnknown,
		model.DestinationTypeUnknown,
		model.DestinationTypeDomain,
		model.DestinationTypeDomain,
	).Scan(&summary).Error; err != nil {
		return nil, err
	}
	totalActual := saturatingDestinationAdd(summary.ActualUp, summary.ActualDown)
	if summary.TotalConnections > 0 {
		summary.DomainConnectionRate = float64(summary.DomainConnections) / float64(summary.TotalConnections)
	}
	if totalActual > 0 {
		summary.DomainByteRate = float64(summary.DomainActual) / float64(totalActual)
	}

	filtered := clientDestinationRangeDB(db, clientID, query.Range, now.UTC())
	if query.Type != DestinationTypeAll {
		filtered = filtered.Where("target_type = ?", query.Type)
	}
	if query.Search != "" {
		filtered = filtered.Where("LOWER(target) LIKE ? ESCAPE '\\'", "%"+escapeLikeLiteral(query.Search)+"%")
	}
	aggregated := filtered.Select(`
		target,
		target_type,
		COALESCE(SUM(actual_up), 0) AS actual_up,
		COALESCE(SUM(actual_down), 0) AS actual_down,
		COALESCE(SUM(billed_up), 0) AS billed_up,
		COALESCE(SUM(billed_down), 0) AS billed_down,
		COALESCE(SUM(connection_count), 0) AS connection_count,
		COALESCE(MAX(last_seen), 0) AS last_seen`).
		Group("target, target_type")

	var total int64
	if err := db.Table("(?) AS client_destination_summary", aggregated).Count(&total).Error; err != nil {
		return nil, err
	}
	items := make([]ClientDestinationItem, 0)
	order := clientDestinationSortExpression(query.Sort) + " " + strings.ToUpper(query.Order) + ", target_type ASC, target ASC"
	if err := db.Table("(?) AS client_destination_summary", aggregated).
		Order(order).
		Offset((query.Page - 1) * query.PageSize).
		Limit(query.PageSize).
		Scan(&items).Error; err != nil {
		return nil, err
	}

	return &ClientDestinationPage{
		Items: items, Total: total, Page: query.Page, PageSize: query.PageSize,
		Range: query.Range, Granularities: clientDestinationGranularities(query.Range),
		Approximate: true, Summary: summary, Collector: status,
	}, nil
}

func normalizeClientDestinationQuery(query ClientDestinationQuery) (ClientDestinationQuery, error) {
	query.Range = strings.TrimSpace(query.Range)
	if query.Range == "" {
		query.Range = DestinationRange24Hours
	}
	switch query.Range {
	case DestinationRange24Hours, DestinationRange7Days, DestinationRange30Days:
	default:
		return query, fmt.Errorf("invalid range %q", query.Range)
	}
	query.Type = strings.ToLower(strings.TrimSpace(query.Type))
	if query.Type == "" {
		query.Type = DestinationTypeAll
	}
	switch query.Type {
	case DestinationTypeAll, model.DestinationTypeDomain, model.DestinationTypeIP, model.DestinationTypeUnknown:
	default:
		return query, fmt.Errorf("invalid destination type %q", query.Type)
	}
	query.Search = strings.ToLower(strings.TrimSpace(query.Search))
	if len(query.Search) > maxDestinationSearchLength {
		return query, fmt.Errorf("search exceeds %d bytes", maxDestinationSearchLength)
	}
	query.Sort = strings.TrimSpace(query.Sort)
	if query.Sort == "" {
		query.Sort = DestinationSortActual
	}
	switch query.Sort {
	case DestinationSortActual, DestinationSortBilled, DestinationSortConnections, DestinationSortLastSeen, DestinationSortTarget, DestinationSortTargetType, DestinationSortActualUp, DestinationSortActualDown:
	default:
		return query, fmt.Errorf("invalid sort %q", query.Sort)
	}
	query.Order = strings.ToLower(strings.TrimSpace(query.Order))
	if query.Order == "" {
		query.Order = DestinationOrderDescending
	}
	if query.Order != DestinationOrderAscending && query.Order != DestinationOrderDescending {
		return query, fmt.Errorf("invalid order %q", query.Order)
	}
	if query.Page <= 0 {
		query.Page = 1
	}
	if query.PageSize <= 0 {
		query.PageSize = defaultDestinationPageSize
	} else if query.PageSize > maxDestinationPageSize {
		query.PageSize = maxDestinationPageSize
	}
	return query, nil
}

func clientDestinationRangeDB(db *gorm.DB, clientID int, destinationRange string, now time.Time) *gorm.DB {
	cutoff24h := now.Add(-24 * time.Hour).Unix()
	query := db.Model(&model.ClientDestinationTraffic{}).Where("client_id = ?", clientID)
	switch destinationRange {
	case DestinationRange7Days:
		cutoff7d := now.Add(-7 * 24 * time.Hour).Unix()
		return query.Where(
			"(granularity = ? AND bucket_start >= ?) OR (granularity = ? AND bucket_start >= ? AND bucket_start < ?)",
			model.DestinationGranularityFiveMinute, cutoff24h,
			model.DestinationGranularityHour, cutoff7d, cutoff24h,
		)
	case DestinationRange30Days:
		cutoff7d := now.Add(-7 * 24 * time.Hour).Unix()
		cutoff30d := now.Add(-30 * 24 * time.Hour).Unix()
		return query.Where(
			"(granularity = ? AND bucket_start >= ?) OR (granularity = ? AND bucket_start >= ? AND bucket_start < ?) OR (granularity = ? AND bucket_start >= ? AND bucket_start < ?)",
			model.DestinationGranularityFiveMinute, cutoff24h,
			model.DestinationGranularityHour, cutoff7d, cutoff24h,
			model.DestinationGranularityDay, cutoff30d, cutoff7d,
		)
	default:
		return query.Where("granularity = ? AND bucket_start >= ?", model.DestinationGranularityFiveMinute, cutoff24h)
	}
}

func clientDestinationSortExpression(sortKey string) string {
	switch sortKey {
	case DestinationSortTargetType:
		return "target_type"
	case DestinationSortActualUp:
		return "actual_up"
	case DestinationSortActualDown:
		return "actual_down"
	case DestinationSortBilled:
		return "billed_up + billed_down"
	case DestinationSortConnections:
		return "connection_count"
	case DestinationSortLastSeen:
		return "last_seen"
	case DestinationSortTarget:
		return "target"
	default:
		return "actual_up + actual_down"
	}
}

func clientDestinationGranularities(destinationRange string) []string {
	switch destinationRange {
	case DestinationRange7Days:
		return []string{model.DestinationGranularityFiveMinute, model.DestinationGranularityHour}
	case DestinationRange30Days:
		return []string{model.DestinationGranularityFiveMinute, model.DestinationGranularityHour, model.DestinationGranularityDay}
	default:
		return []string{model.DestinationGranularityFiveMinute}
	}
}
