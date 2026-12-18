package ipmsg

import (
	"math/rand/v2"
	"time"
)

// Replies to a broadcast entry are spread over a random delay so a whole
// office coming online does not answer in the same instant. The window grows
// with the number of online peers and is capped.
var (
	answerJitterBase = 2 * time.Second
	answerJitterMax  = 8 * time.Second
)

func answerWindow(online int) time.Duration {
	return min(answerJitterBase+time.Duration(online/100)*time.Second, answerJitterMax)
}

func (s *Service) answerLater(id string) {
	if s.ctx.Err() != nil {
		return
	}
	s.mu.Lock()
	if s.pendingAnswers == nil {
		s.pendingAnswers = make(map[string]bool)
	}
	if s.pendingAnswers[id] {
		s.mu.Unlock()
		return
	}
	online := 0
	for _, peer := range s.peers {
		if peer.peer.Online {
			online++
		}
	}
	s.pendingAnswers[id] = true
	s.mu.Unlock()
	window := answerWindow(online)
	delay := time.Duration(0)
	if window > 0 {
		delay = rand.N(window)
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-s.ctx.Done():
		case <-timer.C:
		}
		s.mu.Lock()
		delete(s.pendingAnswers, id)
		s.mu.Unlock()
		if s.ctx.Err() == nil {
			s.answer(s.peer(id))
		}
	}()
}
