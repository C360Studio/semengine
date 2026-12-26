// Package timestamp converts between time.Time and int64 Unix milliseconds,
// the form message metadata stores its times in.
//
// A timestamp of 0 means "not set": ToUnixMs returns 0 for the zero time, and
// ToTime returns the zero time for 0, so a field can be optional without a
// pointer.
//
//	ts := timestamp.ToUnixMs(time.Now())
//	t := timestamp.ToTime(ts)
package timestamp
