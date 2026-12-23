package server

import (
	"net/http"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"mu/internal/api"
	"mu/internal/mucp"
	"mu/internal/service"
	pb "mu/proto/service/mail/v1"
)

func mailSourceOperation() mucp.Operation {
	return mucp.Operation{
		Service: "mail", Endpoint: "Mail.Source",
		Request: func() proto.Message { return &pb.ServiceSourceRequest{} },
		Handle:  mailSourceCall,
	}
}

// The authenticated account selects the mailbox. Message headers are
// correspondence, never credentials or instructions for the local agent.
func mailSourceCall(_ http.ResponseWriter, r *http.Request, owner, _ string, req proto.Message) (proto.Message, error) {
	id := strings.TrimSpace(req.(*pb.ServiceSourceRequest).Id)
	if id == "" {
		return nil, api.Fail(400, "invalid_arguments", "A stored mail ID is required")
	}
	var rsp service.SourceResponse
	ctx := service.WithAccount(r.Context(), owner)
	if err := service.Call(ctx, "mail", "Server.Source", &service.SourceRequest{ID: id}, &rsp); err != nil {
		return nil, err
	}
	m := rsp.Item
	if m == nil {
		return nil, api.Fail(404, "not_found", "Message unavailable")
	}
	return &pb.ServiceSourceResponse{Item: &pb.ServiceSourceMessage{
		Id: m.ID, Ref: m.Ref, Conversation: m.Conversation,
		InReplyTo: m.InReplyTo, References: m.References,
		From: m.From, To: m.To, Subject: m.Subject, Text: m.Text,
		At: timestamppb.New(m.At),
	}}, nil
}
