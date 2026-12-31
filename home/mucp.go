package home

import (
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"mu/agent"
	"mu/agent/brief"
	"mu/inbox"
	"mu/internal/auth"
	"mu/internal/mucp"
	pb "mu/proto/assistant/v1"
	"mu/service/events"
	"net/http"

	"time"
)

func MUCPOperations() []mucp.Operation {
	return []mucp.Operation{{Service: "assistant", Endpoint: "Home.Overview", Capability: "home", Request: func() proto.Message { return &pb.HomeRequest{} }, Handle: func(_ http.ResponseWriter, _ *http.Request, owner, _ string, _ proto.Message) (proto.Message, error) {
		return homeOverview(owner)
	}}}
}

func homeOverview(owner string) (*pb.HomeResponse, error) {
	acc, err := auth.GetAccount(owner)
	if err != nil {
		return nil, err
	}
	// Reuse Home's bounded background refresh; never wait on providers here.
	_, _ = overview(acc)
	out := &pb.HomeResponse{Inbox: inbox.ClientItems(owner, 5), PinnedServices: acc.PinnedServices(), CalendarPending: !events.OverviewFresh(owner), At: timestamppb.Now()}
	for _, a := range agent.ClientAgents(owner) {
		out.Agents = append(out.Agents, &pb.Agent{Id: a.ID, Name: a.Name, Slug: a.Slug, Description: a.Description})
	}
	for _, e := range events.Agenda(events.Upcoming(owner), events.CachedOverview(owner), out.At.AsTime().Local(), time.Time{}) {
		out.Events = append(out.Events, &pb.HomeEvent{Title: e.Title, Location: e.Location, Source: e.Source, Start: timestamppb.New(e.Start), End: timestamppb.New(e.End)})
		if len(out.Events) == 25 {
			break
		}
	}
	if b, ok := brief.Latest(); ok {
		out.Brief = b.Text
	}
	return out, nil
}
