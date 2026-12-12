package domain

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

func LoadTimeZone(name string) (*time.Location, error) {
	if name == "" || name == "Local" || len(name) > 100 {
		return nil, errors.New("invalid time zone")
	}
	if offset, ok := strings.CutPrefix(name, "UTC"); ok &&
		(strings.HasPrefix(offset, "+") || strings.HasPrefix(offset, "-")) {
		hours, err := strconv.Atoi(offset)
		if err != nil || len(offset) > 3 || hours < -12 || hours > 14 {
			return nil, errors.New("invalid UTC offset")
		}
		return time.FixedZone(name, hours*3600), nil
	}
	return time.LoadLocation(name)
}
