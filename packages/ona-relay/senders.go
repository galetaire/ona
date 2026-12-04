package main

// Requests, as in Signal or Instagram: mail from someone you've never
// written to waits in Requests until you accept them. Who you know is
// worked out here, so every device sorts mail the same way: the people
// you've written to (any message of yours, from any app) and the ones you
// accepted, kept in inbox.json.

import (
	"errors"
	"time"
)

// AcceptRequest accepts the given senders, or with Accept false takes them
// back to Requests (Undo).
type AcceptRequest struct {
	Keys   []string `json:"keys"`
	Accept bool     `json:"accept"`
}

func (in *Inbox) Accept(req AcceptRequest) error {
	if len(req.Keys) == 0 {
		return errors.New("whom? No senders were given")
	}
	for _, k := range req.Keys {
		if !hexKeyRE.MatchString(k) {
			return errors.New("that isn't a sender's key")
		}
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	for _, k := range req.Keys {
		if req.Accept {
			if _, ok := in.state.Accepted[k]; !ok {
				in.state.Accepted[k] = time.Now().Unix()
			}
		} else {
			delete(in.state.Accepted, k)
		}
	}
	return in.saveState()
}

// knownSenders: the keys whose mail goes to the Inbox. Callers hold mu.
func (in *Inbox) knownSenders(me string) map[string]bool {
	known := map[string]bool{}
	for k := range in.state.Accepted {
		known[k] = true
	}
	for id, m := range in.messages {
		if m.From != me || in.state.Marks[id].Folder == "deleted" {
			continue
		}
		for _, to := range m.To {
			known[to] = true
		}
	}
	delete(known, me)
	return known
}
