package sess

import (
	"sync"
	"golang.org/x/sync/singleflight"
)

type pool struct {
	lock 		sync.RWMutex
	sessions 	sessions
	flight		singleflight.Group
}

func (p *pool) exists(sid string) bool {
	p.lock.RLock()
	defer p.lock.RUnlock()
	
	_, ok := p.sessions[sid]
	return ok
}

func (p *pool) get(sid string) (*session, bool){
	p.lock.RLock()
	s, ok := p.sessions[sid]
	p.lock.RUnlock()
	if !ok {
		return nil, false
	}
	s.lock.Lock()
	
	//	Check if session still exists
	p.lock.RLock()
	valid := p.sessions[sid] == s
	p.lock.RUnlock()
	if !valid {
		s.lock.Unlock()
		return nil, false
	}
	
	//	Check if session is expired
	if time_unix() > s.expires {
		s.lock.Unlock()
		return nil, true
	}
	return s, false
}

func (p *pool) set(sid string, s *session){
	p.lock.Lock()
	defer p.lock.Unlock()
	p.sessions[sid] = s
}

func (p *pool) delete(sid string){
	p.lock.Lock()
	defer p.lock.Unlock()
	delete(p.sessions, sid)
}

func (p *pool) purge_expired(){
	if !p.lock.TryLock() {
		return
	}
	defer p.lock.Unlock()
	
	time_unix := time_unix()
	for sid, s := range p.sessions {
		if !s.lock.TryLock() {
			continue
		}
		
		if time_unix > s.expires {
			delete(p.sessions, sid)
		}
		
		s.lock.Unlock()
	}
}