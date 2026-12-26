package sess

import (
	"log"
	"fmt"
	"sync"
	"errors"
	"context"
	"encoding/json/v2"
	"encoding/json/jsontext"
	"github.com/clarkk/go-util/rdb"
)

var session_json_options = json.WithUnmarshalers(
	json.UnmarshalFromFunc(func(dec *jsontext.Decoder, v *any) error {
		if dec.PeekKind() == '[' {
			*v = []string(nil)
		}
		return errors.ErrUnsupported
	}),
)

type (
	sessions 		map[string]*session
	session struct {
		sid 		string
		lock 		sync.Mutex
		expires 	int64
		data 		session_data
	}
	
	session_data struct {
		Keys		map[string]any	`json:"keys"`
		Csrf_token	string			`json:"csrf_token"`
	}
)

func (s *session) reset(){
	s.expires = expires()
}

func create_session(sid string) *session {
	s := &session{
		sid:		sid,
		expires:	expires(),
		data:		session_data{
			Keys: map[string]any{},
		},
	}
	s.lock.Lock()
	p.set(sid, s)
	return s
}

func fetch_session(ctx context.Context, sid string) (*session, error){
	//	Get local session
	s, expired := p.get(sid);
	if expired {
		return nil, nil
	}
	if s != nil {
		return s, nil
	}
	
	//	Prevent concurrent cache misses
	_, err, _ := p.flight.Do(sid, func() (any, error){
		if p.exists(sid) {
			return nil, nil
		}
		
		//	Get remote session from Redis
		remote, not_found, err := rdb.Get(ctx, sid_hash(sid))
		if err != nil && !not_found {
			return nil, err
		}
		if remote == "" {
			return nil, nil
		}
		
		//	Copy and use remote session
		s := create_session(sid)
		defer s.lock.Unlock()
		
		if err := json.Unmarshal([]byte(remote), &s.data, session_json_options); err != nil {
			p.delete(sid)
			return nil, err
		}
		
		if s.data.Keys == nil {
			s.data.Keys = map[string]any{}
		}
		
		return nil, nil
	})
	
	if err != nil {
		return nil, err
	}
	
	//	Get and lock local session
	s, _ = p.get(sid)
	return s, nil
}

func update_remote_session(ctx context.Context, s *session) error {
	b, err := json.Marshal(s.data)
	if err != nil {
		return fmt.Errorf("Session remote update JSON encode: %v", err)
	}
	if err := rdb.Set(ctx, sid_hash(s.sid), string(b), session_expires); err != nil {
		return fmt.Errorf("Session remote update: %v", err)
	}
	return nil
}

func refresh_remote_session(ctx context.Context, s *session){
	not_found, err := rdb.Expire(ctx, sid_hash(s.sid), session_expires)
	if err != nil {
		if not_found {
			if err := update_remote_session(ctx, s); err != nil {
				log.Print(err)
			}
		} else {
			log.Printf("Session remote expire: %v", err)
		}
	}
}

func delete_remote_session(ctx context.Context, sid string) error {
	if err := rdb.Del(ctx, sid_hash(sid)); err != nil {
		return fmt.Errorf("Session remote delete: %v", err)
	}
	return nil
}

func (d session_data) copy() session_data {
	copied := make(map[string]any, len(d.Keys))
	for k, v := range d.Keys {
		copied[k] = v
	}
	d.Keys = copied
	return d
}