package service

import (
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	destinationLogCursorKey           = "xray-access"
	maxDestinationLogReadBytes        = 4 << 20
	maxDestinationLogLineBytes        = 64 << 10
	maxDestinationObservationsPerPoll = 10_000
)

type DestinationLogPoll struct {
	Observations  []DestinationObservation
	ParsedLines   int64
	RejectedLines int64
	DroppedLines  int64
	Configured    bool
	Available     bool
}

type destinationLogReader struct {
	db                     *gorm.DB
	resolvePath            func() (string, error)
	file                   *os.File
	filePath               string
	fileID                 string
	cursor                 model.ClientDestinationLogCursor
	cursorReady            bool
	discardingOverlongLine bool
}

func newDestinationLogReader(db *gorm.DB, resolvePath func() (string, error)) *destinationLogReader {
	if resolvePath == nil {
		resolvePath = xray.GetAccessLogPath
	}
	return &destinationLogReader{db: db, resolvePath: resolvePath}
}

func (r *destinationLogReader) Close() error {
	if r.file == nil {
		return nil
	}
	err := r.file.Close()
	r.file = nil
	r.filePath = ""
	r.fileID = ""
	return err
}

func (r *destinationLogReader) Poll() (DestinationLogPoll, error) {
	path, err := r.resolvePath()
	if err != nil {
		return DestinationLogPoll{}, err
	}
	path = strings.TrimSpace(path)
	if path == "" || strings.EqualFold(path, "none") {
		_ = r.Close()
		return DestinationLogPoll{}, nil
	}
	poll := DestinationLogPoll{Configured: true}
	pathInfo, err := os.Stat(path)
	if err != nil {
		return poll, err
	}
	if pathInfo.IsDir() {
		return poll, errors.New("xray access log path is a directory")
	}
	poll.Available = true

	if err := r.loadCursor(); err != nil {
		return poll, err
	}
	if r.file != nil {
		openInfo, statErr := r.file.Stat()
		rotated := statErr != nil || r.filePath != path || !os.SameFile(openInfo, pathInfo)
		if rotated {
			oldPoll, oldOffset, readErr := r.readOpenFile(r.cursor.Offset)
			mergeDestinationLogPoll(&poll, oldPoll)
			if readErr != nil {
				return poll, readErr
			}
			r.cursor.Offset = oldOffset
			if err := r.openCurrent(path); err != nil {
				return poll, err
			}
			r.cursor.Path = path
			r.cursor.FileIdentity = r.fileID
			r.cursor.Offset = 0
			r.discardingOverlongLine = false
		}
	}
	if r.file == nil {
		if err := r.openCurrent(path); err != nil {
			return poll, err
		}
		info, statErr := r.file.Stat()
		if statErr != nil {
			return poll, statErr
		}
		if r.cursor.Key == "" {
			r.cursor = model.ClientDestinationLogCursor{
				Key:          destinationLogCursorKey,
				Path:         path,
				FileIdentity: r.fileID,
				Offset:       info.Size(),
			}
			return poll, r.persistCursor()
		}
		if r.cursor.Path != path || r.cursor.FileIdentity != r.fileID {
			r.cursor.Path = path
			r.cursor.FileIdentity = r.fileID
			r.cursor.Offset = 0
		}
	}

	info, err := r.file.Stat()
	if err != nil {
		return poll, err
	}
	if info.Size() < r.cursor.Offset {
		r.cursor.Offset = 0
		r.discardingOverlongLine = false
	}
	readPoll, nextOffset, err := r.readOpenFile(r.cursor.Offset)
	mergeDestinationLogPoll(&poll, readPoll)
	if err != nil {
		return poll, err
	}
	r.cursor.Path = path
	r.cursor.FileIdentity = r.fileID
	r.cursor.Offset = nextOffset
	return poll, r.persistCursor()
}

func (r *destinationLogReader) loadCursor() error {
	if r.cursorReady {
		return nil
	}
	err := r.db.Where("key = ?", destinationLogCursorKey).First(&r.cursor).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		r.cursor = model.ClientDestinationLogCursor{}
		r.cursorReady = true
		return nil
	}
	if err != nil {
		return err
	}
	r.cursorReady = true
	return nil
}

func (r *destinationLogReader) openCurrent(path string) error {
	if r.file != nil {
		_ = r.file.Close()
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return err
	}
	identity, err := destinationFileIdentity(file, info)
	if err != nil {
		_ = file.Close()
		return err
	}
	r.file = file
	r.filePath = path
	r.fileID = identity
	return nil
}

func (r *destinationLogReader) readOpenFile(offset int64) (DestinationLogPoll, int64, error) {
	var poll DestinationLogPoll
	buffer := make([]byte, maxDestinationLogReadBytes)
	n, err := r.file.ReadAt(buffer, offset)
	if err != nil && !errors.Is(err, io.EOF) {
		return poll, offset, err
	}
	if n == 0 {
		return poll, offset, nil
	}
	data := buffer[:n]
	consumed := 0
	if r.discardingOverlongLine {
		newline := bytes.IndexByte(data, '\n')
		if newline < 0 {
			return poll, offset + int64(n), nil
		}
		consumed = newline + 1
		r.discardingOverlongLine = false
	}

	remaining := data[consumed:]
	lastNewline := bytes.LastIndexByte(remaining, '\n')
	if lastNewline < 0 {
		if len(remaining) > maxDestinationLogLineBytes {
			poll.RejectedLines++
			r.discardingOverlongLine = true
			return poll, offset + int64(n), nil
		}
		return poll, offset + int64(consumed), nil
	}
	complete := remaining[:lastNewline+1]
	consumed += lastNewline + 1
	for _, rawLine := range bytes.Split(complete, []byte{'\n'}) {
		rawLine = bytes.TrimSuffix(rawLine, []byte{'\r'})
		if len(rawLine) == 0 {
			continue
		}
		if len(rawLine) > maxDestinationLogLineBytes {
			poll.RejectedLines++
			continue
		}
		observation, ok := parseDestinationObservation(string(rawLine))
		if !ok {
			poll.RejectedLines++
			continue
		}
		poll.ParsedLines++
		if len(poll.Observations) >= maxDestinationObservationsPerPoll {
			poll.DroppedLines++
			continue
		}
		poll.Observations = append(poll.Observations, observation)
	}
	return poll, offset + int64(consumed), nil
}

func (r *destinationLogReader) persistCursor() error {
	r.cursor.UpdatedAt = time.Now().UnixMilli()
	return r.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		UpdateAll: true,
	}).Create(&r.cursor).Error
}

func mergeDestinationLogPoll(dst *DestinationLogPoll, src DestinationLogPoll) {
	dst.Observations = append(dst.Observations, src.Observations...)
	dst.ParsedLines += src.ParsedLines
	dst.RejectedLines += src.RejectedLines
	dst.DroppedLines += src.DroppedLines
}
