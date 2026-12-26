package system

import (
	"time"

	"github.com/google/uuid"
)

type UUIDGenerator struct{}

func (UUIDGenerator) NewID() string { return uuid.NewString() }

type UTCClock struct{}

func (UTCClock) Now() time.Time { return time.Now().UTC() }
