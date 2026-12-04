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

// SendersRequest is the page's Accept and Block (and their Undo).
type SendersRequest struct {
	Keys   []string `json:"keys"`
	Accept *bool    `json:"accept"`
	Block  *bool    `json:"block"`
}

func checkKeys(keys []string) error {
	if len(keys) == 0 {
		return errors.New("whom? No senders were given")
	}
	for _, k := range keys {
		if !hexKeyRE.MatchString(k) {
			return errors.New("that isn't a sender's key")
		}
	}
	return nil
}

// Accept moves the senders' mail to the Inbox from now on (and unblocks
// them); with on false they go back to Requests (Undo).
func (in *Inbox) Accept(keys []string, on bool) error {
	if err := checkKeys(keys); err != nil {
		return err
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	for _, k := range keys {
		if on {
			if _, ok := in.state.Accepted[k]; !ok {
				in.state.Accepted[k] = time.Now().Unix()
			}
			delete(in.state.Blocked, k)
		} else {
			delete(in.state.Accepted, k)
		}
	}
	return in.saveState()
}

// Block sends the senders' mail to Trash: what's here now and whatever they
// send later, which Trash deletes after 30 days. With on false they're
// unblocked; their mail stays where it is (the page's Undo moves it back).
func (in *Inbox) Block(keys []string, on bool) error {
	if err := checkKeys(keys); err != nil {
		return err
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	now := time.Now().Unix()
	for _, k := range keys {
		if !on {
			delete(in.state.Blocked, k)
			continue
		}
		in.state.Blocked[k] = now
		delete(in.state.Accepted, k)
		for id, m := range in.messages {
			if mark := in.state.Marks[id]; m.From == k && (mark.Folder == "" || mark.Folder == "archive") {
				mark.Folder, mark.At = "trash", now
				in.state.Marks[id] = mark
			}
		}
	}
	return in.saveState()
}

// trashIfBlocked puts a new message from a blocked sender in Trash; it
// reports whether it did. Callers hold mu.
func (in *Inbox) trashIfBlocked(m Message) bool {
	at, blocked := in.state.Blocked[m.From]
	if !blocked || m.CreatedAt < at || in.state.Marks[m.ID] != (Mark{}) {
		return false // mail from before the block stays where you put it
	}
	in.state.Marks[m.ID] = Mark{Folder: "trash", At: time.Now().Unix()}
	return true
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
	for k := range in.state.Blocked {
		delete(known, k)
	}
	delete(known, me)
	return known
}
