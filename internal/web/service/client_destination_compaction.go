package service

import (
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"

	"gorm.io/gorm"
)

const destinationCompactionBatchSize = 5_000

func CompactClientDestinationTraffic(now time.Time) error {
	return compactClientDestinationTraffic(database.GetDB(), now)
}

func compactClientDestinationTraffic(db *gorm.DB, now time.Time) error {
	now = now.UTC()
	if err := compactDestinationGranularity(
		db,
		model.DestinationGranularityFiveMinute,
		model.DestinationGranularityHour,
		now.Add(-24*time.Hour).Unix(),
		int64(time.Hour/time.Second),
	); err != nil {
		return err
	}
	if err := compactDestinationGranularity(
		db,
		model.DestinationGranularityHour,
		model.DestinationGranularityDay,
		now.Add(-7*24*time.Hour).Unix(),
		int64((24*time.Hour)/time.Second),
	); err != nil {
		return err
	}
	return deleteExpiredDestinationTraffic(db, now.Add(-30*24*time.Hour).Unix())
}

func compactDestinationGranularity(db *gorm.DB, sourceGranularity, destinationGranularity string, cutoff, destinationWidth int64) error {
	for {
		processed := 0
		err := db.Transaction(func(tx *gorm.DB) error {
			var sources []model.ClientDestinationTraffic
			if err := tx.Where("granularity = ? AND bucket_start < ?", sourceGranularity, cutoff).
				Order("id ASC").Limit(destinationCompactionBatchSize).Find(&sources).Error; err != nil {
				return err
			}
			processed = len(sources)
			if processed == 0 {
				return nil
			}

			type aggregateKey struct {
				ClientID    int
				InboundKey  int
				BucketStart int64
				TargetType  string
				Target      string
			}
			aggregates := make(map[aggregateKey]*model.ClientDestinationTraffic)
			ids := make([]uint, 0, len(sources))
			for i := range sources {
				source := &sources[i]
				ids = append(ids, source.ID)
				bucketStart := floorDestinationTimestamp(source.BucketStart, destinationWidth)
				key := aggregateKey{
					ClientID: source.ClientID, InboundKey: source.InboundKey, BucketStart: bucketStart,
					TargetType: source.TargetType, Target: source.Target,
				}
				aggregate := aggregates[key]
				if aggregate == nil {
					var inboundID *int
					if source.InboundID != nil {
						value := *source.InboundID
						inboundID = &value
					}
					aggregate = &model.ClientDestinationTraffic{
						ClientID: source.ClientID, InboundID: inboundID, InboundKey: source.InboundKey,
						BucketStart: bucketStart, Granularity: destinationGranularity,
						TargetType: source.TargetType, Target: source.Target,
					}
					aggregates[key] = aggregate
				}
				aggregate.ActualUp = saturatingDestinationAdd(aggregate.ActualUp, source.ActualUp)
				aggregate.ActualDown = saturatingDestinationAdd(aggregate.ActualDown, source.ActualDown)
				aggregate.BilledUp = saturatingDestinationAdd(aggregate.BilledUp, source.BilledUp)
				aggregate.BilledDown = saturatingDestinationAdd(aggregate.BilledDown, source.BilledDown)
				aggregate.ConnectionCount = saturatingDestinationAdd(aggregate.ConnectionCount, source.ConnectionCount)
				aggregate.LastSeen = maxDestinationInt64(aggregate.LastSeen, source.LastSeen)
			}
			for _, aggregate := range aggregates {
				if err := upsertClientDestinationTraffic(tx, aggregate); err != nil {
					return err
				}
			}
			return tx.Where("id IN ?", ids).Delete(&model.ClientDestinationTraffic{}).Error
		})
		if err != nil {
			return err
		}
		if processed == 0 {
			return nil
		}
	}
}

func deleteExpiredDestinationTraffic(db *gorm.DB, cutoff int64) error {
	widths := map[string]int64{
		model.DestinationGranularityFiveMinute: int64(destinationBucketDuration / time.Second),
		model.DestinationGranularityHour:       int64(time.Hour / time.Second),
		model.DestinationGranularityDay:        int64((24 * time.Hour) / time.Second),
	}
	return db.Transaction(func(tx *gorm.DB) error {
		for granularity, width := range widths {
			if err := tx.Where("granularity = ? AND bucket_start <= ?", granularity, cutoff-width).
				Delete(&model.ClientDestinationTraffic{}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func floorDestinationTimestamp(timestamp, width int64) int64 {
	if width <= 0 {
		return timestamp
	}
	return timestamp - timestamp%width
}
