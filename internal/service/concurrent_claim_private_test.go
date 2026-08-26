package service

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/11DingKing/cotton-field-response/internal/database"
	"github.com/11DingKing/cotton-field-response/internal/domain"
	"github.com/11DingKing/cotton-field-response/internal/repository"
)

func TestConcurrentExpertClaimsHaveSingleWinner(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, filepath.Join(t.TempDir(), "claims.db")); if err != nil { t.Fatal(err) }; defer db.Close()
	store := repository.New(db); clock := &fixedClock{value: time.Date(2026,8,26,8,0,0,0,time.UTC)}; svc := New(store, Options{Clock:clock})
	seed, err := svc.Bootstrap(ctx); if err != nil { t.Fatal(err) }
	var tech, expert domain.User
	if err := store.Read(ctx, func(q *repository.Queries) error { var e error; tech,e=q.UserByID(ctx,seed.TechID); if e!=nil{return e}; expert,e=q.UserByID(ctx,seed.ExpertID); return e }); err != nil { t.Fatal(err) }
	inc, err := svc.SubmitIncident(ctx, func() domain.User { var f domain.User; _=store.Read(ctx,func(q *repository.Queries) error { var e error; f,e=q.UserByID(ctx,seed.FarmerID); return e }); return f }(), SubmitIncidentInput{FieldID:seed.FieldID,CropBatchID:seed.CropBatchID,Symptom:"棉株叶片出现连续黄斑并伴有明显卷曲",Severity:3,IdempotencyKey:"claim-private",Media:[]domain.Media{{ObjectKey:"photos/claim.jpg",ContentType:"image/jpeg",Checksum:"claim-sum",CapturedAt:clock.Now().Add(-time.Minute)}}}); if err != nil { t.Fatal(err) }
	v, err := svc.Transition(ctx, tech, inc.Incident.ID, domain.StatusValidated, 1); if err != nil { t.Fatal(err) }; tri, err := svc.Transition(ctx, tech, v.ID, domain.StatusTriaged, v.Version); if err != nil { t.Fatal(err) }
	// A second expert in the same region gives the concurrent requests distinct identities and slots.
	second := expert; second.ID="expert-two"; second.Email="expert-two@example.test"; if err := store.WithinTx(ctx,func(q *repository.Queries) error{return q.CreateUser(ctx,second)}); err != nil { t.Fatal(err) }
	start:=make(chan struct{}); results:=make(chan error,2); var wg sync.WaitGroup
	for i,eid:=range []string{expert.ID,second.ID} { wg.Add(1); go func(i int,eid string){ defer wg.Done(); <-start; _,e:=svc.AssignExpert(ctx,tech,AssignInput{IncidentID:tri.ID,ExpertID:eid,SlotStart:clock.Now().Add(time.Duration(i+1)*time.Hour),Duration:15*time.Minute,ExpectedVersion:tri.Version}); results<-e }(i,eid) }
	close(start); wg.Wait(); close(results)
	successes:=0; conflicts:=0; for e:=range results { if e==nil {successes++} else if errors.Is(e,domain.ErrConflict) {conflicts++} else {t.Fatalf("unexpected claim error: %v",e)} }
	if successes!=1 || conflicts!=1 { t.Fatalf("success/conflict=%d/%d",successes,conflicts) }
	var assignments int; if err:=db.QueryRowContext(ctx,"SELECT COUNT(*) FROM assignments WHERE incident_id=? AND status IN ('reserved','accepted')",tri.ID).Scan(&assignments); err!=nil {t.Fatal(err)}; if assignments!=1 {t.Fatalf("active assignments=%d",assignments)}
}
