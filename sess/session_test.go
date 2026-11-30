package sess

/*
	Test
	# go test . -count=1 -race -v
*/

import (
	"fmt"
	"time"
	"sync"
	"testing"
	"math/rand/v2"
)

func Test_session(t *testing.T){
	expires 		:= 60 * 5
	purge_interval 	:= 60
	Init(expires, "", "", purge_interval)
	
	t.Run("mutex race conditions", func(t *testing.T){
		sid, s := test_create_session()
		
		s.Write(map[string]any{
			"counter": 0,
		})
		s.close(false)
		
		var wg sync.WaitGroup
		
		for i := range 100 {
			wg.Add(1)
			
			go func(i int){
				defer wg.Done()
				
				sess, expired := p.get(sid)
				if sess == nil || expired {
					t.Errorf("Unable to fetch session")
					return
				}
				
				sess.reset()
				
				s := wrap_session(sess)
				defer s.close(false)
				
				data := s.Data()
				
				counter, ok := data["counter"].(int)
				if !ok {
					t.Errorf("Invalid counter")
					return
				}
				
				//	Simulate processing time
				time.Sleep(rand.N(100 * time.Millisecond))
				
				data["counter"] = counter + 1
				s.Write(data)
				
				fmt.Printf("updated: %s (%d)\n", sid, i)
			}(i)
		}
		
		wg.Wait()
		
		s = test_fetch_session(t, sid)
		defer s.close(false)
		
		if got := s.Data()["counter"]; got != 100 {
			t.Fatalf("Counter want 100 but got %v", got)
		}
	})
	
	t.Run("working copy", func(t *testing.T){
		_, s := test_create_session()
		defer s.close(false)
		
		s.data.Csrf_token = "csrf123"
		
		data := map[string]any{
			"user_id": "123",
		}
		
		s.Write(data)
		
		//	Permanent session must remain unchanged
		if len(s.sess.data.Keys) != 0 {
			t.Fatal("Permanent session changed before commit")
		}
		
		if s.sess.data.Csrf_token != "" {
			t.Fatal("Permanent CSRF token changed before commit")
		}
		
		//	Check that Write creates a copy
		data["user_id"] = "456"
		
		if s.Data()["user_id"] != "123" {
			t.Fatal("Write did not copy data")
		}
		
		//	Check that Data returns a copy
		data = s.Data()
		data["user_id"] = "789"
		
		if s.Data()["user_id"] != "123" {
			t.Fatal("Data did not return a copy")
		}
		
		//	Check that Write preserves CSRF
		if s.csrf_token() != "csrf123" {
			t.Fatal("CSRF token changed")
		}
		
		//	Commit
		s.close(false)
		
		sess, _ := p.get(s.sid)
		if sess == nil {
			t.Fatal("Unable to fetch committed session")
		}
		defer sess.lock.Unlock()
		
		if sess.data.Keys["user_id"] != "123" {
			t.Fatal("Session data not committed")
		}
		
		if sess.data.Csrf_token != "csrf123" {
			t.Fatal("CSRF token not committed")
		}
	})
	
	t.Run("write back", func(t *testing.T){
		sid, s1 := test_create_session()
		
		s1.Write(map[string]any{
			"user_id": "123",
		})
		s1.close(false)
		
		s2 := test_fetch_session(t, sid)
		
		s2.Write(map[string]any{
			"user_id": "456",
		})
		s2.close(false)
		
		//	Write back from an older request
		if err := s1.write_back(map[string]any{
			"status": "active",
		}, false); err != nil {
			t.Fatal(err)
		}
		
		s3 := test_fetch_session(t, sid)
		defer s3.close(false)
		
		data := s3.Data()
		
		if data["user_id"] != "456" {
			t.Fatal("Write_back overwrote newer session data")
		}
		
		if data["status"] != "active" {
			t.Fatal("Write_back did not update session")
		}
		
		if s1.Data()["user_id"] != "123" {
			t.Fatal("Original working copy changed")
		}
		
		if s1.Data()["status"] != "active" {
			t.Fatal("Write_back did not update working copy")
		}
	})
	
	t.Run("integrity", func(t *testing.T){
		var (
			want	string
			got		string
		)
		
		sid, s1 := test_create_session()
		
		//	Update session 1
		s1.Write(map[string]any{
			"test": "a",
		})
		s1.close(false)
		if !s1.Closed() {
			t.Fatalf("Session not properly closed")
		}
		fmt.Printf("updated session 1: %s\n", sid)
		
		want 	= "a"
		got 	= s1.Data()["test"].(string)
		if got != want {
			t.Fatalf("Session data want [%s] but got [%s]",
				want,
				got,
			)
		}
		
		//	Update session 2
		s2 := test_fetch_session(t, sid)
		s2.Write(map[string]any{
			"test": "b",
		})
		s2.close(false)
		if !s2.Closed() {
			t.Fatalf("Session not properly closed")
		}
		fmt.Printf("updated session 2: %s\n", sid)
		
		want 	= "a"
		got 	= s1.Data()["test"].(string)
		if got != want {
			t.Fatalf("Session data want [%s] but got [%s]",
				want,
				got,
			)
		}
	})
	
	t.Run("integrity closed", func(t *testing.T){
		sid, s1 := test_create_session()
		
		s1.Write(map[string]any{
			"user_id": "123",
		})
		s1.close(false)
		
		s2 := test_fetch_session(t, sid)
		
		s2.Write(map[string]any{
			"user_id": "456",
		})
		s2.generate_CSRF()
		
		s2_csrf := s2.csrf_token()
		
		s2.close(false)
		
		if !s1.Closed() || !s2.Closed() {
			t.Fatal("Session not properly closed")
		}
		
		if s1.Data()["user_id"] != "123" {
			t.Fatal("Session 1 data changed")
		}
		
		if s1.csrf_token() != "" {
			t.Fatal("Session 1 CSRF token changed")
		}
		
		if s2.Data()["user_id"] != "456" {
			t.Fatal("Session 2 data incorrect")
		}
		
		if s2_csrf == "" {
			t.Fatal("CSRF token not generated")
		}
		
		if s2.csrf_token() != s2_csrf {
			t.Fatal("Session 2 CSRF token changed")
		}
	})
}

func test_fetch_session(t *testing.T, sid string) *Session {
	t.Helper()
	
	sess, expired := p.get(sid)
	if sess == nil || expired {
		t.Fatalf("Unable to fetch session")
	}
	sess.reset()
	return wrap_session(sess)
}

func test_create_session() (string, *Session){
	sid := uuid_string()
	fmt.Println("created: "+sid)
	return sid, wrap_session(create_session(sid))
}