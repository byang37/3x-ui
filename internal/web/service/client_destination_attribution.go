package service

import (
	"errors"
	"math"
	"math/big"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	destinationBucketDuration = 5 * time.Minute
	destinationActiveLifetime = 10 * time.Minute
	maxActiveDestinationKeys  = 20_000
	maxCollectorErrorLength   = 512
)

type destinationObservationReader interface {
	Poll() (DestinationLogPoll, error)
	Close() error
}

type destinationKey struct {
	ClientID   int
	InboundKey int
	Target     string
	TargetType string
}

type activeDestination struct {
	LastSeen          time.Time
	Multiplier        float64
	CountBucketStart  int64
	BucketConnections int64
}

type destinationBucketKey struct {
	destinationKey
	BucketStart int64
}

type weightedDestination struct {
	Key    destinationKey
	Weight int64
}

type destinationAllocation struct {
	Key   destinationKey
	Bytes int64
}

type ClientDestinationCollectorStatus struct {
	Configured          bool   `json:"configured"`
	Available           bool   `json:"available"`
	LastError           string `json:"lastError"`
	ParsedLines         int64  `json:"parsedLines"`
	RejectedLines       int64  `json:"rejectedLines"`
	UnknownClients      int64  `json:"unknownClients"`
	DomainObservations  int64  `json:"domainObservations"`
	IPObservations      int64  `json:"ipObservations"`
	DroppedObservations int64  `json:"droppedObservations"`
	AttributedBytes     int64  `json:"attributedBytes"`
	UnknownBytes        int64  `json:"unknownBytes"`
	FlushFailures       int64  `json:"flushFailures"`
	CompactionFailures  int64  `json:"compactionFailures"`
	LastObservation     int64  `json:"lastObservation"`
	LastFlush           int64  `json:"lastFlush"`
}

type DestinationTrafficCollector struct {
	mu      sync.Mutex
	db      *gorm.DB
	reader  destinationObservationReader
	active  map[destinationKey]*activeDestination
	pending map[destinationBucketKey]*model.ClientDestinationTraffic
	status  ClientDestinationCollectorStatus
}

func NewDestinationTrafficCollector() *DestinationTrafficCollector {
	db := database.GetDB()
	return newDestinationTrafficCollector(db, newDestinationLogReader(db, nil))
}

func newDestinationTrafficCollector(db *gorm.DB, reader destinationObservationReader) *DestinationTrafficCollector {
	return &DestinationTrafficCollector{
		db:      db,
		reader:  reader,
		active:  make(map[destinationKey]*activeDestination),
		pending: make(map[destinationBucketKey]*model.ClientDestinationTraffic),
	}
}

var (
	defaultDestinationCollectorOnce sync.Once
	defaultDestinationCollector     *DestinationTrafficCollector
)

func DefaultDestinationTrafficCollector() *DestinationTrafficCollector {
	defaultDestinationCollectorOnce.Do(func() {
		defaultDestinationCollector = NewDestinationTrafficCollector()
	})
	return defaultDestinationCollector
}

func FlushDefaultDestinationTrafficCollector() error {
	if defaultDestinationCollector == nil {
		return nil
	}
	return defaultDestinationCollector.Flush()
}

func (c *DestinationTrafficCollector) Collect(clientTraffics []*xray.ClientTraffic, now time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil || c.reader == nil {
		return errors.New("destination traffic collector is not initialized")
	}
	now = now.UTC()
	poll, err := c.reader.Poll()
	if err != nil {
		c.status.Available = false
		c.setLastError(err)
		return err
	}
	c.status.Configured = poll.Configured
	c.status.Available = poll.Available
	c.status.LastError = ""
	c.status.ParsedLines = saturatingDestinationAdd(c.status.ParsedLines, poll.ParsedLines)
	c.status.RejectedLines = saturatingDestinationAdd(c.status.RejectedLines, poll.RejectedLines)
	c.status.DroppedObservations = saturatingDestinationAdd(c.status.DroppedObservations, poll.DroppedLines)
	return c.collectObservedLocked(poll.Observations, clientTraffics, now, false)
}

// CollectObserved attributes observations supplied by an embedded protocol
// runtime. Unlike Collect, it does not require or poll the Xray access log.
func (c *DestinationTrafficCollector) CollectObserved(observations []DestinationObservation, clientTraffics []*xray.ClientTraffic, now time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil {
		return errors.New("destination traffic collector is not initialized")
	}
	return c.collectObservedLocked(observations, clientTraffics, now.UTC(), true)
}

func (c *DestinationTrafficCollector) collectObservedLocked(observations []DestinationObservation, clientTraffics []*xray.ClientTraffic, now time.Time, scopeInbound bool) error {
	if err := c.recordObservations(observations); err != nil {
		c.setLastError(err)
		return err
	}
	c.expireActive(now)
	if err := c.attributeClientTraffics(clientTraffics, now, scopeInbound); err != nil {
		c.setLastError(err)
		return err
	}
	if err := c.flushBefore(destinationBucketStart(now)); err != nil {
		c.status.FlushFailures = saturatingDestinationAdd(c.status.FlushFailures, 1)
		c.setLastError(err)
		return err
	}
	return nil
}

func (c *DestinationTrafficCollector) Flush() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.pending) == 0 {
		return nil
	}
	keys := make([]destinationBucketKey, 0, len(c.pending))
	for key := range c.pending {
		keys = append(keys, key)
	}
	if err := c.flushKeys(keys); err != nil {
		c.status.FlushFailures = saturatingDestinationAdd(c.status.FlushFailures, 1)
		c.setLastError(err)
		return err
	}
	return nil
}

func (c *DestinationTrafficCollector) Status() ClientDestinationCollectorStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status
}

func (c *DestinationTrafficCollector) RecordCompactionFailure() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.status.CompactionFailures = saturatingDestinationAdd(c.status.CompactionFailures, 1)
}

func (c *DestinationTrafficCollector) setLastError(err error) {
	if err == nil {
		c.status.LastError = ""
		return
	}
	message := err.Error()
	if len(message) > maxCollectorErrorLength {
		message = message[:maxCollectorErrorLength]
	}
	c.status.LastError = message
}

type destinationRoute struct {
	ClientID          int     `gorm:"column:client_id"`
	Email             string  `gorm:"column:email"`
	InboundID         int     `gorm:"column:inbound_id"`
	InboundTag        string  `gorm:"column:inbound_tag"`
	TrafficMultiplier float64 `gorm:"column:traffic_multiplier"`
}

func (c *DestinationTrafficCollector) recordObservations(observations []DestinationObservation) error {
	if len(observations) == 0 {
		return nil
	}
	emails := make([]string, 0, len(observations))
	tags := make([]string, 0, len(observations))
	emailSeen := make(map[string]struct{})
	tagSeen := make(map[string]struct{})
	for _, observation := range observations {
		if _, ok := emailSeen[observation.Email]; !ok {
			emailSeen[observation.Email] = struct{}{}
			emails = append(emails, observation.Email)
		}
		if _, ok := tagSeen[observation.InboundTag]; !ok {
			tagSeen[observation.InboundTag] = struct{}{}
			tags = append(tags, observation.InboundTag)
		}
	}
	var routes []destinationRoute
	if err := c.db.Table("clients").
		Select("clients.id AS client_id, clients.email AS email, inbounds.id AS inbound_id, inbounds.tag AS inbound_tag, inbounds.traffic_multiplier AS traffic_multiplier").
		Joins("JOIN client_inbounds ON client_inbounds.client_id = clients.id").
		Joins("JOIN inbounds ON inbounds.id = client_inbounds.inbound_id").
		Where("clients.email IN ? AND inbounds.tag IN ? AND inbounds.node_id IS NULL", emails, tags).
		Scan(&routes).Error; err != nil {
		return err
	}
	routeByEmailTag := make(map[string]destinationRoute, len(routes))
	for _, route := range routes {
		routeByEmailTag[route.Email+"\x00"+route.InboundTag] = route
	}

	for _, observation := range observations {
		route, ok := routeByEmailTag[observation.Email+"\x00"+observation.InboundTag]
		if !ok {
			c.status.UnknownClients = saturatingDestinationAdd(c.status.UnknownClients, 1)
			continue
		}
		key := destinationKey{
			ClientID:   route.ClientID,
			InboundKey: route.InboundID,
			Target:     observation.Target,
			TargetType: observation.TargetType,
		}
		if _, exists := c.active[key]; !exists && len(c.active) >= maxActiveDestinationKeys {
			c.evictOldestActive()
			c.status.DroppedObservations = saturatingDestinationAdd(c.status.DroppedObservations, 1)
		}
		bucketStart := destinationBucketStart(observation.At)
		active := c.active[key]
		if active == nil {
			active = &activeDestination{}
			c.active[key] = active
		}
		if observation.At.After(active.LastSeen) {
			active.LastSeen = observation.At
		}
		active.Multiplier = normalizeTrafficMultiplier(route.TrafficMultiplier)
		if active.CountBucketStart != bucketStart {
			active.CountBucketStart = bucketStart
			active.BucketConnections = 0
		}
		active.BucketConnections = saturatingDestinationAdd(active.BucketConnections, 1)
		c.addPending(key, bucketStart, 0, 0, 0, 0, 1, observation.At.Unix())
		c.status.LastObservation = maxDestinationInt64(c.status.LastObservation, observation.At.Unix())
		switch observation.TargetType {
		case model.DestinationTypeDomain:
			c.status.DomainObservations = saturatingDestinationAdd(c.status.DomainObservations, 1)
		case model.DestinationTypeIP:
			c.status.IPObservations = saturatingDestinationAdd(c.status.IPObservations, 1)
		}
	}
	return nil
}

func (c *DestinationTrafficCollector) evictOldestActive() {
	var oldestKey destinationKey
	var oldest *activeDestination
	for key, candidate := range c.active {
		if oldest == nil || candidate.LastSeen.Before(oldest.LastSeen) ||
			(candidate.LastSeen.Equal(oldest.LastSeen) && destinationKeyLess(key, oldestKey)) {
			oldestKey = key
			oldest = candidate
		}
	}
	if oldest != nil {
		delete(c.active, oldestKey)
	}
}

func (c *DestinationTrafficCollector) expireActive(now time.Time) {
	for key, active := range c.active {
		if now.Sub(active.LastSeen) > destinationActiveLifetime {
			delete(c.active, key)
		}
	}
}

type destinationClientRow struct {
	ID    int    `gorm:"column:id"`
	Email string `gorm:"column:email"`
}

type destinationInboundMultiplier struct {
	ID                int     `gorm:"column:id"`
	TrafficMultiplier float64 `gorm:"column:traffic_multiplier"`
}

func (c *DestinationTrafficCollector) attributeClientTraffics(traffics []*xray.ClientTraffic, now time.Time, scopeInbound bool) error {
	if len(traffics) == 0 {
		return nil
	}
	emails := make([]string, 0, len(traffics))
	inboundIDs := make([]int, 0, len(traffics))
	emailSeen := make(map[string]struct{})
	inboundSeen := make(map[int]struct{})
	for _, traffic := range traffics {
		if traffic == nil {
			continue
		}
		if _, ok := emailSeen[traffic.Email]; !ok {
			emailSeen[traffic.Email] = struct{}{}
			emails = append(emails, traffic.Email)
		}
		if traffic.InboundId > 0 {
			if _, ok := inboundSeen[traffic.InboundId]; !ok {
				inboundSeen[traffic.InboundId] = struct{}{}
				inboundIDs = append(inboundIDs, traffic.InboundId)
			}
		}
	}
	var clients []destinationClientRow
	if len(emails) > 0 {
		if err := c.db.Model(&model.ClientRecord{}).Select("id, email").Where("email IN ?", emails).Scan(&clients).Error; err != nil {
			return err
		}
	}
	clientByEmail := make(map[string]int, len(clients))
	for _, client := range clients {
		clientByEmail[client.Email] = client.ID
	}
	var inbounds []destinationInboundMultiplier
	if len(inboundIDs) > 0 {
		if err := c.db.Model(&model.Inbound{}).Select("id, traffic_multiplier").
			Where("id IN ? AND node_id IS NULL", inboundIDs).Scan(&inbounds).Error; err != nil {
			return err
		}
	}
	multiplierByInbound := make(map[int]float64, len(inbounds))
	for _, inbound := range inbounds {
		multiplierByInbound[inbound.ID] = normalizeTrafficMultiplier(inbound.TrafficMultiplier)
	}

	for _, traffic := range traffics {
		if traffic == nil {
			continue
		}
		up := maxDestinationInt64(traffic.Up, 0)
		down := maxDestinationInt64(traffic.Down, 0)
		if up == 0 && down == 0 {
			continue
		}
		clientID, ok := clientByEmail[traffic.Email]
		if !ok {
			c.status.UnknownClients = saturatingDestinationAdd(c.status.UnknownClients, 1)
			continue
		}
		inboundID := 0
		if scopeInbound {
			inboundID = traffic.InboundId
		}
		targets := c.weightedTargets(clientID, inboundID, now)
		if len(targets) == 0 {
			inboundKey := 0
			multiplier := float64(1)
			if configuredMultiplier, exists := multiplierByInbound[traffic.InboundId]; exists {
				inboundKey = traffic.InboundId
				multiplier = configuredMultiplier
			}
			key := destinationKey{ClientID: clientID, InboundKey: inboundKey, TargetType: model.DestinationTypeUnknown}
			c.addPending(key, destinationBucketStart(now), up, down, scaleTraffic(up, multiplier), scaleTraffic(down, multiplier), 0, now.Unix())
			c.status.UnknownBytes = saturatingDestinationAdd(c.status.UnknownBytes, saturatingDestinationAdd(up, down))
			continue
		}

		upAllocations := allocateDestinationBytes(targets, up)
		downAllocations := allocateDestinationBytes(targets, down)
		downByKey := make(map[destinationKey]int64, len(downAllocations))
		for _, allocation := range downAllocations {
			downByKey[allocation.Key] = allocation.Bytes
		}
		for _, allocation := range upAllocations {
			active := c.active[allocation.Key]
			allocatedDown := downByKey[allocation.Key]
			lastSeen := now.Unix()
			multiplier := float64(1)
			if active != nil {
				lastSeen = active.LastSeen.Unix()
				multiplier = active.Multiplier
			}
			c.addPending(allocation.Key, destinationBucketStart(now), allocation.Bytes, allocatedDown,
				scaleTraffic(allocation.Bytes, multiplier), scaleTraffic(allocatedDown, multiplier), 0, lastSeen)
		}
		c.status.AttributedBytes = saturatingDestinationAdd(c.status.AttributedBytes, saturatingDestinationAdd(up, down))
	}
	return nil
}

func (c *DestinationTrafficCollector) weightedTargets(clientID, inboundID int, now time.Time) []weightedDestination {
	currentBucket := destinationBucketStart(now)
	targets := make([]weightedDestination, 0)
	for key, active := range c.active {
		if key.ClientID != clientID || (inboundID > 0 && key.InboundKey != inboundID) {
			continue
		}
		age := now.Sub(active.LastSeen)
		if age > destinationActiveLifetime {
			continue
		}
		factor := int64(1)
		if age <= time.Minute {
			factor = 4
		} else if age <= 5*time.Minute {
			factor = 2
		}
		connections := int64(1)
		if active.CountBucketStart == currentBucket && active.BucketConnections > 0 {
			connections = active.BucketConnections
		}
		weight := saturatingDestinationMultiply(connections, factor)
		targets = append(targets, weightedDestination{Key: key, Weight: weight})
	}
	sort.Slice(targets, func(i, j int) bool { return destinationKeyLess(targets[i].Key, targets[j].Key) })
	return targets
}

func allocateDestinationBytes(targets []weightedDestination, total int64) []destinationAllocation {
	if total < 0 {
		total = 0
	}
	allocations := make([]destinationAllocation, len(targets))
	if len(targets) == 0 {
		return allocations
	}
	sumWeight := new(big.Int)
	for i, target := range targets {
		allocations[i].Key = target.Key
		if target.Weight > 0 {
			sumWeight.Add(sumWeight, big.NewInt(target.Weight))
		}
	}
	if sumWeight.Sign() == 0 || total == 0 {
		return allocations
	}
	totalBig := big.NewInt(total)
	type remainderRank struct {
		index     int
		remainder *big.Int
		weight    int64
	}
	ranks := make([]remainderRank, 0, len(targets))
	allocated := int64(0)
	for i, target := range targets {
		if target.Weight <= 0 {
			ranks = append(ranks, remainderRank{index: i, remainder: new(big.Int)})
			continue
		}
		product := new(big.Int).Mul(totalBig, big.NewInt(target.Weight))
		quotient, remainder := new(big.Int), new(big.Int)
		quotient.QuoRem(product, sumWeight, remainder)
		allocations[i].Bytes = quotient.Int64()
		allocated += allocations[i].Bytes
		ranks = append(ranks, remainderRank{index: i, remainder: remainder, weight: target.Weight})
	}
	sort.SliceStable(ranks, func(i, j int) bool {
		if cmp := ranks[i].remainder.Cmp(ranks[j].remainder); cmp != 0 {
			return cmp > 0
		}
		if ranks[i].weight != ranks[j].weight {
			return ranks[i].weight > ranks[j].weight
		}
		return destinationKeyLess(targets[ranks[i].index].Key, targets[ranks[j].index].Key)
	})
	for remaining, i := total-allocated, int64(0); i < remaining; i++ {
		allocations[ranks[i%int64(len(ranks))].index].Bytes++
	}
	return allocations
}

func (c *DestinationTrafficCollector) addPending(key destinationKey, bucketStart, actualUp, actualDown, billedUp, billedDown, connections, lastSeen int64) {
	bucketKey := destinationBucketKey{destinationKey: key, BucketStart: bucketStart}
	row := c.pending[bucketKey]
	if row == nil {
		var inboundID *int
		if key.InboundKey > 0 {
			id := key.InboundKey
			inboundID = &id
		}
		row = &model.ClientDestinationTraffic{
			ClientID:    key.ClientID,
			InboundID:   inboundID,
			InboundKey:  key.InboundKey,
			BucketStart: bucketStart,
			Granularity: model.DestinationGranularityFiveMinute,
			Target:      key.Target,
			TargetType:  key.TargetType,
		}
		c.pending[bucketKey] = row
	}
	row.ActualUp = saturatingDestinationAdd(row.ActualUp, actualUp)
	row.ActualDown = saturatingDestinationAdd(row.ActualDown, actualDown)
	row.BilledUp = saturatingDestinationAdd(row.BilledUp, billedUp)
	row.BilledDown = saturatingDestinationAdd(row.BilledDown, billedDown)
	row.ConnectionCount = saturatingDestinationAdd(row.ConnectionCount, connections)
	row.LastSeen = maxDestinationInt64(row.LastSeen, lastSeen)
}

func (c *DestinationTrafficCollector) flushBefore(bucketStart int64) error {
	keys := make([]destinationBucketKey, 0)
	for key := range c.pending {
		if key.BucketStart < bucketStart {
			keys = append(keys, key)
		}
	}
	return c.flushKeys(keys)
}

func (c *DestinationTrafficCollector) flushKeys(keys []destinationBucketKey) error {
	if len(keys) == 0 {
		return nil
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].BucketStart != keys[j].BucketStart {
			return keys[i].BucketStart < keys[j].BucketStart
		}
		return destinationKeyLess(keys[i].destinationKey, keys[j].destinationKey)
	})
	err := c.db.Transaction(func(tx *gorm.DB) error {
		for _, key := range keys {
			row := c.pending[key]
			if row == nil {
				continue
			}
			if err := upsertClientDestinationTraffic(tx, row); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, key := range keys {
		delete(c.pending, key)
	}
	c.status.LastFlush = time.Now().Unix()
	return nil
}

func upsertClientDestinationTraffic(tx *gorm.DB, row *model.ClientDestinationTraffic) error {
	updates := clause.Assignments(map[string]any{
		"actual_up":        gorm.Expr(clampedTrafficAddExpr("actual_up"), row.ActualUp, row.ActualUp),
		"actual_down":      gorm.Expr(clampedTrafficAddExpr("actual_down"), row.ActualDown, row.ActualDown),
		"billed_up":        gorm.Expr(clampedTrafficAddExpr("billed_up"), row.BilledUp, row.BilledUp),
		"billed_down":      gorm.Expr(clampedTrafficAddExpr("billed_down"), row.BilledDown, row.BilledDown),
		"connection_count": gorm.Expr(clampedTrafficAddExpr("connection_count"), row.ConnectionCount, row.ConnectionCount),
		"last_seen":        gorm.Expr("CASE WHEN last_seen > ? THEN last_seen ELSE ? END", row.LastSeen, row.LastSeen),
	})
	return tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "client_id"}, {Name: "inbound_key"}, {Name: "bucket_start"},
			{Name: "granularity"}, {Name: "target_type"}, {Name: "target"},
		},
		DoUpdates: updates,
	}).Create(row).Error
}

func destinationBucketStart(at time.Time) int64 {
	seconds := at.UTC().Unix()
	width := int64(destinationBucketDuration / time.Second)
	return seconds - seconds%width
}

func destinationKeyLess(a, b destinationKey) bool {
	if a.ClientID != b.ClientID {
		return a.ClientID < b.ClientID
	}
	if a.InboundKey != b.InboundKey {
		return a.InboundKey < b.InboundKey
	}
	if a.TargetType != b.TargetType {
		return a.TargetType < b.TargetType
	}
	return strings.Compare(a.Target, b.Target) < 0
}

func saturatingDestinationAdd(a, b int64) int64 {
	if a < 0 {
		a = 0
	}
	if b <= 0 {
		return a
	}
	if a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}

func saturatingDestinationMultiply(a, b int64) int64 {
	if a <= 0 || b <= 0 {
		return 0
	}
	if a > math.MaxInt64/b {
		return math.MaxInt64
	}
	return a * b
}

func maxDestinationInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
