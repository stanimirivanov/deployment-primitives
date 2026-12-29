// Package receipt retains one immutable, attempt-bound JSON observation per name.
package receipt

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"github.com/stanimirivanov/deployment-primitives/durable"
	"github.com/stanimirivanov/deployment-primitives/lock"
	"github.com/stanimirivanov/deployment-primitives/strictjson"
)

type Phase string

const (
	Intent          Phase = "intent"
	Acknowledgement Phase = "acknowledgement"
	Proof           Phase = "proof"
)

type Attempt struct {
	Request, Target, Writer, ID string
	Phase                       Phase
}

// Expected binds an independently supplied identity and digest of the original
// evidence bytes, including whitespace. A phase never implies another phase.
type Expected struct {
	Attempt Attempt
	SHA256  [32]byte
}

type Store struct {
	Lock *lock.Handle
	Name string
}

var ErrBinding = errors.New("invalid or mismatched receipt")

type envelope struct {
	Version  int
	Attempt  Attempt
	Evidence []byte
}

const maxEvidence = 64 << 20
const maxRecord = 90 << 20

func encode(a Attempt, data []byte) ([]byte, error) {
	for _, field := range []string{a.Request, a.Target, a.Writer, a.ID} {
		if len(field) == 0 || len(field) > 4096 || !utf8.ValidString(field) {
			return nil, ErrBinding
		}
	}
	if a.Phase != Intent && a.Phase != Acknowledgement && a.Phase != Proof {
		return nil, ErrBinding
	}
	if _, err := strictjson.DecodeObject(data, strictjson.Limits{MaxBytes: maxEvidence, MaxDepth: 128}); err != nil {
		return nil, err
	}
	return json.Marshal(envelope{1, a, data})
}

// CommitOnce returns true if the exact record was already present.
// After uncertain publication recover with LoadBound under the same lock scope.
func (s Store) CommitOnce(a Attempt, data []byte) (bool, error) {
	raw, err := encode(a, data)
	if err != nil {
		return false, err
	}
	return durable.RetainIdentical(s.Lock, s.Name, raw)
}

// LoadBound never writes or invokes an action. Require byte-for-byte canonical
// envelope encoding to reject unknown, duplicate, aliased or missing fields.
func (s Store) LoadBound(expected Expected) ([]byte, error) {
	raw, err := durable.Read(s.Lock, s.Name, maxRecord)
	if err != nil {
		return nil, err
	}
	var record envelope
	if json.Unmarshal(raw, &record) != nil || record.Attempt != expected.Attempt || sha256.Sum256(record.Evidence) != expected.SHA256 {
		return nil, ErrBinding
	}
	canonical, err := encode(expected.Attempt, record.Evidence)
	if err != nil || !bytes.Equal(raw, canonical) {
		return nil, ErrBinding
	}
	return record.Evidence, nil
}
