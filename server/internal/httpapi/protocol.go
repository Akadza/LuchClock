package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/netip"

	"github.com/Akadza/LuchClock/server/internal/deviceproto"
	"github.com/Akadza/LuchClock/server/internal/devices"
)

func protocolLocal(req *http.Request) bool {
	peer, err := netip.ParseAddrPort(req.RemoteAddr)
	// Browser pages cannot use the development API via cross-origin requests.
	return err == nil && peer.Addr().Unmap().IsLoopback() && req.Header.Get("Origin") == "" &&
		(req.Host == "127.0.0.1:8080" || req.Host == "127.0.0.1" || loopbackHost(req.Host))
}

func loopbackHost(host string) bool {
	addr, err := netip.ParseAddrPort(host)
	return err == nil && addr.Addr().Unmap().IsLoopback()
}

func protocolError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
}

func readProtocol(w http.ResponseWriter, req *http.Request, dst any) bool {
	if !protocolLocal(req) { protocolError(w, 403, "loopback_only"); return false }
 return readProtocolBody(w,req,dst)
}

func readProtocolBody(w http.ResponseWriter,req *http.Request,dst any) bool {
 media, _, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if err != nil || media != "application/json" { protocolError(w, 415, "expected_json"); return false }
	req.Body = http.MaxBytesReader(w, req.Body, deviceproto.MaxBody)
	decoder := json.NewDecoder(req.Body)
	decoder.DisallowUnknownFields()
	err = decoder.Decode(dst)
	if err == nil {
		if err = decoder.Decode(new(any)); err == io.EOF { return true }
	}
	var limit *http.MaxBytesError
	if errors.As(err, &limit) { protocolError(w, 413, "body_too_large") } else { protocolError(w, 400, "invalid_json") }
	return false
}

func protocolReply(w http.ResponseWriter, reply any, err error) {
	switch {
	case errors.Is(err, devices.ErrUnknownDevice): protocolError(w, 404, err.Error())
	case errors.Is(err, devices.ErrInvalidExchange): protocolError(w, 400, err.Error())
	case errors.Is(err, devices.ErrSessionRequired), errors.Is(err, devices.ErrStaleSequence), errors.Is(err,devices.ErrResultUnknown): protocolError(w, 409, err.Error())
	case errors.Is(err, devices.ErrJournalUnavailable): protocolError(w, 503, err.Error())
	case err != nil: protocolError(w, 500, "internal_error")
	default:
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(reply)
	}
}

func registerProtocol(mux *http.ServeMux, registry *devices.Registry) {
	mux.HandleFunc("POST /api/v1/simulator/{id}/hello", func(w http.ResponseWriter, req *http.Request) {
		var h deviceproto.Hello
		if !readProtocol(w, req, &h) { return }
		reply, err := registry.HelloSimulated(req.PathValue("id"), h)
		protocolReply(w, reply, err)
	})
	mux.HandleFunc("POST /api/v1/simulator/{id}/exchange", func(w http.ResponseWriter, req *http.Request) {
		var x deviceproto.Exchange
		if !readProtocol(w, req, &x) { return }
		reply, err := registry.ExchangeSimulated(req.PathValue("id"), x)
		protocolReply(w, reply, err)
	})
}
