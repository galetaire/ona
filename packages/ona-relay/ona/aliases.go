package ona

// Aliases: a name of your own for someone ("Marc Nadal" for hi@marcnadal),
// which only you see. It's kept by their key, not their address: if the name
// ever passes to someone else, the alias doesn't go with it. Aliases are
// part of the state your devices share, encrypted to yourself
// ("alias:<key>", state.go), and go when you forget the person.

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxAlias = 60

// cleanAlias: alias on one line, its spaces tidied, without invisible
// characters.
func cleanAlias(alias string) string {
	alias = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case r == '\u200c', r == '\u200d':
			return r // joiners, which emoji and some scripts need
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, alias)
	return strings.Join(strings.Fields(alias), " ")
}

// SetAlias gives the person with this key an alias; an empty one takes it
// away.
func (in *Inbox) SetAlias(pubkey, alias string) error {
	if !hexKeyRE.MatchString(pubkey) {
		return errors.New("whose alias? That isn't a key")
	}
	if !utf8.ValidString(alias) {
		return errors.New("the alias isn't valid text")
	}
	alias = cleanAlias(alias)
	if utf8.RuneCountInString(alias) > maxAlias {
		return fmt.Errorf("that alias is too long: at most %d characters", maxAlias)
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	if alias == "" {
		delete(in.state.Aliases, pubkey)
	} else {
		if in.state.Aliases == nil {
			in.state.Aliases = map[string]string{}
		}
		in.state.Aliases[pubkey] = alias
	}
	return in.saveState()
}
