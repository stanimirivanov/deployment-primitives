// Package effects describes actions as data and compares complete execution traces.
// It has no execution, policy or adapter interface.
package effects

import (
	"errors"
	"fmt"
	"slices"
)

type Kind uint8

const (
	Prerequisite Kind = iota + 1
	Read
	Download
	Write
	Transition
	Remove
	Proof
)

type Condition uint8

const (
	Always Condition = iota
	Cold
	Warm
)

type Effect struct {
	Kind  Kind
	Scope string
	When  Condition
}
type Action struct {
	Name  string
	Steps []Effect
}

// Key is the owner's exact identity for all selected inputs and target.
type Selection struct {
	Key  string
	Warm bool
}
type Observation struct {
	Kind  Kind
	Scope string
}
type Trace struct {
	Action    string
	Selection Selection
	Observed  []Observation
}
type Plan struct {
	action    string
	selection Selection
	steps     []Effect
}

// Describe freezes the ordered effects applicable to this selection.
func Describe(action Action, selection Selection) (Plan, error) {
	if action.Name == "" || selection.Key == "" {
		return Plan{}, errors.New("missing action or selection")
	}
	p := Plan{action: action.Name, selection: selection}
	for _, e := range action.Steps {
		if e.Kind < Prerequisite || e.Kind > Proof || e.Scope == "" || e.When > Warm {
			return Plan{}, errors.New("invalid effect")
		}
		if e.When == Always || (e.When == Warm) == selection.Warm {
			p.steps = append(p.steps, e)
		}
	}
	return p, nil
}
func (p Plan) Steps() []Effect { return slices.Clone(p.steps) }

// Mismatch identifies the first differing or absent step without logging scopes.
type Mismatch struct{ Index int }

func (m *Mismatch) Error() string { return fmt.Sprintf("effect mismatch at index %d", m.Index) }

func (p Plan) Compare(t Trace) error {
	if p.action == "" || p.action != t.Action || p.selection != t.Selection {
		return errors.New("action or selection mismatch")
	}
	for i, e := range p.steps {
		if i >= len(t.Observed) || t.Observed[i] != (Observation{e.Kind, e.Scope}) {
			return &Mismatch{i}
		}
	}
	if len(t.Observed) != len(p.steps) {
		return &Mismatch{len(p.steps)}
	}
	return nil
}
