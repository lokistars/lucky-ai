package provider

import (
	"errors"
	"net/http"
	"reflect"
)

type UpstreamError struct {
	Status int
	Err    error
}

func (e *UpstreamError) Error() string { return e.Err.Error() }

func (e *UpstreamError) Unwrap() error { return e.Err }

func WrapUpstream(err error) error {
	if err == nil {
		return nil
	}
	var ue *UpstreamError
	if errors.As(err, &ue) {
		return err
	}
	status := statusFromError(err)
	if status < http.StatusBadRequest || status > 599 {
		status = http.StatusBadGateway
	}
	return &UpstreamError{Status: status, Err: err}
}

func statusFromError(err error) int {
	for err != nil {
		switch e := err.(type) {
		case interface{ StatusCode() int }:
			return e.StatusCode()
		case interface{ HTTPStatusCode() int }:
			return e.HTTPStatusCode()
		}
		if s := statusField(err); s != 0 {
			return s
		}
		err = errors.Unwrap(err)
	}
	return 0
}

func statusField(err error) int {
	v := reflect.ValueOf(err)
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return 0
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return 0
	}
	f := v.FieldByName("StatusCode")
	if !f.IsValid() || !f.CanInt() {
		return 0
	}
	return int(f.Int())
}
