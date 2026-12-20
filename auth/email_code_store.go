package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"math/big"
	"sync"
	"time"
)

const (
	maxEmailCodeAttempts = 5
	emailCodeLength      = 6
)

type emailCodeRecord struct {
	CodeHash  [sha256.Size]byte
	ExpiresAt time.Time
	Attempts  int
}

type emailCodeStore struct {
	mu       sync.Mutex
	codes    map[string]emailCodeRecord
	lastSent map[string]time.Time
}

func newEmailCodeStore() *emailCodeStore {
	return &emailCodeStore{
		codes:    make(map[string]emailCodeRecord),
		lastSent: make(map[string]time.Time),
	}
}

func (s *emailCodeStore) put(nonce, code string, expires time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.codes == nil {
		s.codes = make(map[string]emailCodeRecord)
	}
	s.cleanupLocked(time.Now())
	s.codes[nonce] = emailCodeRecord{
		CodeHash:  sha256.Sum256([]byte(code)),
		ExpiresAt: expires,
	}
}

func (s *emailCodeStore) consume(nonce, code string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.cleanupLocked(time.Now())

	rec, ok := s.codes[nonce]
	if !ok || rec.ExpiresAt.Before(time.Now()) || rec.Attempts >= maxEmailCodeAttempts {
		delete(s.codes, nonce)
		return false
	}

	got := sha256.Sum256([]byte(code))
	if subtle.ConstantTimeCompare(got[:], rec.CodeHash[:]) != 1 {
		rec.Attempts++
		if rec.Attempts >= maxEmailCodeAttempts {
			delete(s.codes, nonce)
		} else {
			s.codes[nonce] = rec
		}
		return false
	}

	delete(s.codes, nonce)
	return true
}

func (s *emailCodeStore) delete(nonce string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.codes, nonce)
}

func (s *emailCodeStore) cleanupLocked(now time.Time) {
	for nonce, rec := range s.codes {
		if rec.ExpiresAt.Before(now) {
			delete(s.codes, nonce)
		}
	}
}

func (s *emailCodeStore) canSend(email string, interval time.Duration) bool {
	if interval <= 0 {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.lastSent == nil {
		s.lastSent = make(map[string]time.Time)
	}
	now := time.Now()
	for key, sent := range s.lastSent {
		if now.Sub(sent) > 10*interval {
			delete(s.lastSent, key)
		}
	}
	if last, ok := s.lastSent[email]; ok && now.Sub(last) < interval {
		return false
	}
	return true
}

func (s *emailCodeStore) markSent(email string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.lastSent == nil {
		s.lastSent = make(map[string]time.Time)
	}
	s.lastSent[email] = time.Now()
}

func newEmailCode() (string, error) {
	limit := new(big.Int).Exp(big.NewInt(10), big.NewInt(emailCodeLength), nil)
	n, err := rand.Int(rand.Reader, limit)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%0*d", emailCodeLength, n.Int64()), nil
}
