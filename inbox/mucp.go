package inbox

import (
	"fmt"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"mu/internal/api"
	"mu/internal/mucp"
	"mu/internal/thread"
	pb "mu/proto/assistant/v1"
	"net/http"
	"time"
)

func MUCPOperations() []mucp.Operation {
	return []mucp.Operation{
		{Service: "assistant", Endpoint: "Inbox.List", Capability: "inbox", Request: func() proto.Message { return &pb.ListInboxRequest{} }, Handle: inboxCall},
		{Service: "assistant", Endpoint: "Inbox.Read", Capability: "inbox", Request: func() proto.Message { return &pb.ReadInboxRequest{} }, Handle: inboxCall},
		{Service: "assistant", Endpoint: "Inbox.MarkRead", Capability: "inbox", Writes: true, Request: func() proto.Message { return &pb.MarkInboxReadRequest{} }, Handle: inboxCall},
	}
}
func inboxItem(t conversationState) *pb.InboxItem {
	return &pb.InboxItem{Id: t.ID, Subject: t.Subject, Channel: t.Client, Unread: t.IsUnread, Held: t.Held, Updated: timestamppb.New(t.Updated), Actions: []string{"Inbox.Read", "Inbox.MarkRead"}}
}

func ClientItems(owner string, limit int) []*pb.InboxItem {
	return clientItems(owner, "all", limit)
}
func clientItems(owner, filter string, limit int) []*pb.InboxItem {
	rows := list(owner, "", filter, limit)
	out := make([]*pb.InboxItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, inboxItem(row.conversationState()))
	}
	return out
}
func inboxCall(_ http.ResponseWriter, _ *http.Request, owner, _ string, q proto.Message) (proto.Message, error) {
	switch q := q.(type) {
	case *pb.ListInboxRequest:
		filter := "all"
		if q.UnreadOnly {
			filter = "unread"
		}
		items := clientItems(owner, filter, 0)
		page, next, err := mucp.Page(items, q.PageSize, q.PageToken, fmt.Sprintf("%s/inbox/list/%t", owner, q.UnreadOnly))
		return &pb.ListInboxResponse{Items: page, NextPageToken: next}, err
	case *pb.ReadInboxRequest:
		t, messages, err := read(owner, q.Id, 0)
		if err != nil {
			return nil, err
		}
		page, next, err := mucp.Page(messages, q.PageSize, q.PageToken, owner+"/inbox/read/"+t.ID)
		out := &pb.ReadInboxResponse{Item: inboxItem(t), NextPageToken: next}
		for _, m := range page {
			role := pb.Role_ROLE_PERSON
			if m.Role == thread.RoleAgent {
				role = pb.Role_ROLE_AGENT
			} else if m.Role != thread.RolePerson {
				continue
			}
			out.Messages = append(out.Messages, &pb.Message{Id: m.ID, Role: role, Text: m.Text, At: timestamppb.New(m.At)})
		}
		return out, err
	case *pb.MarkInboxReadRequest:
		t, err := setRead(owner, q.Id, !q.Unread, time.Now().UTC())
		if err != nil {
			return nil, err
		}
		return inboxItem(t), nil
	}
	return nil, api.Fail(400, "invalid_arguments", "Unknown inbox request")
}
