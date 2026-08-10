package model

const (
	DestinationGranularityFiveMinute = "five_minute"
	DestinationGranularityHour       = "hour"
	DestinationGranularityDay        = "day"

	DestinationTypeDomain  = "domain"
	DestinationTypeIP      = "ip"
	DestinationTypeUnknown = "unknown"
)

// ClientDestinationTraffic stores approximate per-client destination traffic
// in tiered time buckets. InboundKey mirrors InboundID and uses zero for a
// missing inbound so unique upserts behave identically on SQLite and Postgres,
// whose ordinary unique indexes otherwise treat NULL values as distinct.
type ClientDestinationTraffic struct {
	ID              uint   `json:"id" gorm:"primaryKey;autoIncrement"`
	ClientID        int    `json:"clientId" gorm:"column:client_id;not null;uniqueIndex:idx_client_destination_bucket,priority:1;index:idx_client_destination_time,priority:1;index:idx_client_destination_target,priority:1"`
	InboundID       *int   `json:"inboundId,omitempty" gorm:"column:inbound_id;index"`
	InboundKey      int    `json:"-" gorm:"column:inbound_key;not null;default:0;uniqueIndex:idx_client_destination_bucket,priority:2"`
	BucketStart     int64  `json:"bucketStart" gorm:"column:bucket_start;not null;uniqueIndex:idx_client_destination_bucket,priority:3;index:idx_client_destination_time,priority:2;index:idx_client_destination_target,priority:4"`
	Granularity     string `json:"granularity" gorm:"size:16;not null;uniqueIndex:idx_client_destination_bucket,priority:4"`
	TargetType      string `json:"targetType" gorm:"column:target_type;size:8;not null;uniqueIndex:idx_client_destination_bucket,priority:5;index:idx_client_destination_target,priority:2"`
	Target          string `json:"target" gorm:"size:253;not null;uniqueIndex:idx_client_destination_bucket,priority:6;index:idx_client_destination_target,priority:3"`
	ActualUp        int64  `json:"actualUp" gorm:"column:actual_up;not null;default:0"`
	ActualDown      int64  `json:"actualDown" gorm:"column:actual_down;not null;default:0"`
	BilledUp        int64  `json:"billedUp" gorm:"column:billed_up;not null;default:0"`
	BilledDown      int64  `json:"billedDown" gorm:"column:billed_down;not null;default:0"`
	ConnectionCount int64  `json:"connectionCount" gorm:"column:connection_count;not null;default:0"`
	LastSeen        int64  `json:"lastSeen" gorm:"column:last_seen;not null;default:0"`
}

type ClientDestinationLogCursor struct {
	Key          string `json:"key" gorm:"primaryKey;size:64"`
	Path         string `json:"path" gorm:"not null"`
	FileIdentity string `json:"fileIdentity" gorm:"column:file_identity;size:255;not null"`
	Offset       int64  `json:"offset" gorm:"not null;default:0"`
	UpdatedAt    int64  `json:"updatedAt" gorm:"column:updated_at;not null;default:0"`
}
