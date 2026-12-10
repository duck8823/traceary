//go:build darwin || linux

package runtime

import (
	"context"
	"errors"
	"net"
	"time"

	app "github.com/duck8823/traceary/application/runtime"
)

func (s *daemonServer) handle(conn *net.UnixConn, endpoint *daemonSocket) {
	stop := context.AfterFunc(s.ctx, func() { _ = conn.Close() })
	defer stop()
	defer s.endEffectReply(conn)
	if verifyRuntimePeer(conn) != nil || !s.endpointCurrent(endpoint) {
		return
	}
	seen := make(map[string]struct{})
	hello := true
	for {
		if conn.SetDeadline(time.Now().Add(s.daemon.options.IOTimeout)) != nil {
			return
		}
		data, err := readRuntimeFrame(conn)
		if err != nil {
			return
		}
		var request runtimeRequest
		err = decodeRuntimeJSON(data, &request)
		if err != nil {
			code := "invalid"
			if errors.Is(err, app.ErrRuntimeUnsupported) {
				code = "unsupported"
			}
			_ = writeRuntimeFrame(conn, runtimeResponse{Version: RuntimeProtocolVersion, Code: code})
			return
		}
		if !boundedRuntimeID(request.ID, false) || !boundedRuntimeID(request.Operation, false) || len(request.Operation) > 64 || !s.endpointCurrent(endpoint) {
			_ = writeRuntimeFrame(conn, runtimeResponse{Version: RuntimeProtocolVersion, Code: "invalid"})
			return
		}
		if _, duplicate := seen[request.ID]; duplicate || len(seen) >= 1024 {
			_ = writeRuntimeFrame(conn, runtimeResponse{Version: RuntimeProtocolVersion, ID: request.ID, Code: "invalid"})
			return
		}
		seen[request.ID] = struct{}{}
		reply := runtimeResponse{Version: RuntimeProtocolVersion, ID: request.ID}
		if request.Control != nil {
			clear(data)
		}
		if !request.singleArm() {
			reply.Code = "invalid"
			_ = writeRuntimeFrame(conn, reply)
			return
		}
		if hello {
			if request.Operation != "hello" || request.Role != endpoint.role || request != (runtimeRequest{Version: request.Version, ID: request.ID, Operation: request.Operation, Role: request.Role}) {
				reply.Code = "invalid"
				_ = writeRuntimeFrame(conn, reply)
				return
			}
			reply.Code = "ok"
			reply.Role = endpoint.role
			hello = false
		} else if request.Role != "" {
			reply.Code = "invalid"
		} else if request.SelectedObservation != nil || request.Operation == selectedObservationOperation {
			s.selectedObservationReply(&reply, request, endpoint, len(data))
		} else if request.History != nil {
			if endpoint.role != "management" {
				reply.Code = "unsupported"
			} else {
				s.historyReply(&reply, request.History)
			}
		} else if request.HistoryHint != nil {
			if endpoint.role != "observations" {
				reply.Code = "unsupported"
			} else {
				s.historyHintReply(&reply)
			}
		} else if request.Lifecycle != nil {
			clean := endpoint.role == "management" && request.Control == nil && request.Receipt == nil && request.Attach == nil && request.Observation == nil && request.Launch == nil && request.Page == nil
			if clean {
				admitted := true
				if request.Operation == "shutdown_confirm" || request.Operation == "update_handoff" {
					admitted = s.beginEffectReply(conn)
				}
				if admitted {
					s.lifecycleReply(&reply, request.Lifecycle, request.Operation)
				} else {
					reply.Code = "busy"
				}
			} else {
				reply.Code = "unsupported"
			}
		} else if request.Resume != nil || request.Operation == "resume" {
			if endpoint.role != "management" {
				reply.Code = "unsupported"
			} else if request.Resume == nil {
				reply.Code = "invalid"
			} else {
				s.resumeReply(&reply, request.Resume)
			}
		} else if request.Control != nil || request.Receipt != nil {
			clear(data)
			clean := request.Attach == nil && request.Observation == nil && request.Launch == nil && request.Page == nil && endpoint.role == "management"
			switch {
			case clean && request.Control != nil && request.Receipt == nil && (request.Operation == "input" || request.Operation == "resize" || request.Operation == "stop"):
				if request.Operation != "stop" || s.beginEffectReply(conn) {
					s.controlReply(&reply, request.Control, request.Operation)
				} else {
					reply.Code = "busy"
				}
			case clean && request.Receipt != nil && request.Control == nil && request.Operation == "receipt":
				s.receiptReply(&reply, request.Receipt)
			default:
				reply.Code = "unsupported"
			}
		} else {
			switch {
			case endpoint.role == "management" && request.Operation == "attach" && request.Attach != nil && request.Page == nil && request.Launch == nil && request.Observation == nil:
				s.attach(conn, request)
				return
			case endpoint.role == "management" && request.Attach == nil && request.Operation == "status" && request.Observation == nil && request.Launch == nil && request.Page == nil:
				delivery := "unavailable"
				capabilities := []string{"status"}
				if s.daemon.receiver != nil || s.daemon.options.CausalReceiver != nil {
					delivery = "configured"
					capabilities = append(capabilities, "observe_metadata")
					if s.degraded.Load() {
						delivery = "degraded"
					}
				}
				if s.history != nil {
					capabilities = append(capabilities, "history_page", "history_hint")
				}
				state := "listening"
				if s.runtime != nil {
					disabled := s.runtime.Disabled()
					if !disabled {
						capabilities = append(capabilities, selectedObservationOperation)
						delivery = "configured"
						if s.degraded.Load() {
							delivery = "degraded"
						}
					}
					capabilities = append(capabilities, "list_runs", "attach", "stop", "receipt", "shutdown_plan")
					if !s.runtime.ShutdownInProgress() {
						capabilities = append(capabilities, "input", "resize")
					}
					if disabled {
						state = "draining"
					} else {
						capabilities = append(capabilities, "launch")
						if s.runtime.SupportsResume() {
							capabilities = append(capabilities, "resume")
						}
					}
				}
				reply.Code = "ok"
				reply.Status = &runtimeStatusRecord{RuntimeProtocolVersion, s.epoch, state, capabilities, delivery}
			case endpoint.role == "observations" && request.Attach == nil && request.Operation == "observe" && request.Observation != nil && request.Launch == nil && request.Page == nil:
				metadata := request.Observation.metadata()
				if !validObservation(metadata) {
					reply.Code = "invalid"
				} else if s.daemon.receiver == nil && s.daemon.options.CausalReceiver == nil {
					reply.Code = "unsupported"
				} else if s.daemon.options.CausalReceiver != nil && metadata.Epoch != s.epoch {
					reply.Code = "changed"
				} else if !s.enqueue(metadata, len(data)) {
					reply.Code = "busy"
				} else {
					reply.Code = "queued"
				}
			case endpoint.role == "management" && request.Attach == nil && request.Operation == "launch" && request.Launch != nil && request.Page == nil && request.Observation == nil:
				s.launchReply(&reply, request.Launch)
			case endpoint.role == "management" && request.Attach == nil && request.Operation == "list_runs" && request.Page != nil && request.Launch == nil && request.Observation == nil:
				s.pageReply(&reply, request.Page)
			default:
				reply.Code = "unsupported"
			}
		}
		if conn.SetWriteDeadline(time.Now().Add(s.daemon.options.IOTimeout)) != nil {
			return
		}
		if writeRuntimeFrame(conn, reply) != nil {
			return
		}
		s.endEffectReply(conn)
		if reply.Code != "ok" && reply.Code != "queued" {
			return
		}
	}
}
