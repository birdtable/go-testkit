package testkit

import (
	"net/http"
	"reflect"
	"sync/atomic"
	"unsafe"
)

// onceField is the field of http.Transport chose reads. A test names one net/http lacks, to run the
// fallback.
var onceField = "nextProtoOnce" //nolint:gochecknoglobals // a test names a field net/http lacks, to run the fallback

// chose is whether tr's protocol choice has been made: net/http's unexported nextProtoOnce, a
// sync.Once whose done is an atomic.Bool as go1.27.4 has them, read by its address with an atomic
// load and never written. Where the field or its done is not found so, chose says true, and Dials
// closes the transport's idle connections as it would have, running the choice then.
// TestDialsFindsTheTransportsOnce fails on a Go that renames either.
func chose(tr *http.Transport) bool {
	once := reflect.ValueOf(tr).Elem().FieldByName(onceField)
	if !once.IsValid() || once.Kind() != reflect.Struct {
		return true
	}
	done := once.FieldByName("done")
	if !done.IsValid() || done.Type() != reflect.TypeFor[atomic.Bool]() {
		return true
	}
	return (*atomic.Bool)(unsafe.Pointer(done.UnsafeAddr())).Load() //nolint:gosec // G103: net/http's once flag, read atomically and never written; the one read of a standard library type's unexported field, ruled for chose alone
}

// choiceReadsDials is whether tr's protocol choice, made now, would read its dial functions, so a
// DialContext written before it would turn HTTP/2 off: none of the fields that decide it first is set.
func choiceReadsDials(tr *http.Transport) bool {
	return !tr.ForceAttemptHTTP2 && tr.Protocols == nil && tr.TLSNextProto == nil && tr.TLSClientConfig == nil && tr.DialContext == nil && tr.Dial == nil //nolint:staticcheck // the deprecated Dial is read, as the transport reads it
}
