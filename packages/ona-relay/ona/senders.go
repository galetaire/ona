package ona

// Requests, as in Signal or Instagram: mail from someone you've never
// written to waits in Requests until you accept them. Who you know is
// worked out here, so every device sorts mail the same way: the people
// you've written to (any message of yours, from any app) and the ones you
// accepted, kept in inbox.json.
//
// Forgetting someone takes them out of People: their conversations go to
// Trash, and Ona forgets their name, your alias for them and that you
// accepted them. Mail from
// before that moment no longer counts for them (you wrote to them, the name
// it gives, whether it waits in Unverified), wherever it is; so if they
// write again, they're a stranger, in Requests.

import (
	"errors"
	"time"
)

// SendersRequest is the page's Accept and Block (and their Undo).
type SendersRequest struct {
	Keys   []string `json:"keys"`
	Accept *bool    `json:"accept"`
	Block  *bool    `json:"block"`
	Forget *bool    `json:"forget"`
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

// Forget forgets the people (see above) and moves the messages given (the
// conversations they're in, as the page groups them) to Trash; with on
// false it only stops forgetting them (the page's Undo puts the messages
// back, accepts and names them again).
func (in *Inbox) Forget(keys, ids []string, on bool) error {
	if err := checkKeys(keys); err != nil {
		return err
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	if !on {
		for _, k := range keys {
			delete(in.state.Forgotten, k)
		}
		return in.saveState()
	}
	for _, k := range keys {
		if _, blocked := in.state.Blocked[k]; blocked {
			return errors.New("they're blocked: forgetting them would forget that too, so unblock them first")
		}
	}
	in.loadChecks()
	in.loadAvatars()
	now := time.Now().Unix()
	for _, k := range keys {
		in.state.Forgotten[k] = now
		delete(in.state.Contacts, k)
		delete(in.state.Aliases, k)
		delete(in.state.Accepted, k)
		delete(in.checks, k)
		if _, ok := in.avatars[k]; ok {
			delete(in.avatars, k)
			in.avatarsDirty = true
		}
	}
	for _, id := range ids {
		if _, ok := in.messages[id]; !ok {
			continue
		}
		if mark := in.state.Marks[id]; mark.Folder == "" || mark.Folder == "archive" {
			mark.Folder, mark.At = "trash", now
			in.state.Marks[id] = mark
		}
	}
	// avatars.json is written at the next refresh (saveAvatars takes mu)
	return in.saveState()
}

// forgotten: whether a message from or to key is from before you forgot
// them. Callers hold mu.
func (in *Inbox) forgotten(key string, m Message) bool {
	at, ok := in.state.Forgotten[key]
	return ok && m.CreatedAt <= at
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
			if !in.forgotten(to, m) {
				known[to] = true
			}
		}
	}
	for k := range in.state.Blocked {
		delete(known, k)
	}
	delete(known, me)
	return known
}
