package service

import (
 "context"
 "path/filepath"
 "testing"
 "time"
 "github.com/11DingKing/cotton-field-response/internal/database"
 "github.com/11DingKing/cotton-field-response/internal/domain"
 "github.com/11DingKing/cotton-field-response/internal/repository"
)

func TestIncidentListNeverCrossesActorRegion(t *testing.T) {
 ctx:=context.Background(); db,err:=database.Open(ctx,filepath.Join(t.TempDir(),"regions.db")); if err!=nil{t.Fatal(err)}; defer db.Close(); store:=repository.New(db); svc:=New(store,Options{})
 seed,err:=svc.Bootstrap(ctx); if err!=nil{t.Fatal(err)}
 var farmer,manager domain.User; if err:=store.Read(ctx,func(q *repository.Queries)error{var e error; farmer,e=q.UserByID(ctx,seed.FarmerID); if e!=nil{return e}; manager,e=q.UserByID(ctx,seed.ManagerID); return e});err!=nil{t.Fatal(err)}
 inc,err:=svc.SubmitIncident(ctx,farmer,SubmitIncidentInput{FieldID:seed.FieldID,CropBatchID:seed.CropBatchID,Symptom:"棉株叶片出现连续黄斑并伴有明显卷曲",Severity:3,IdempotencyKey:"region-private",Media:[]domain.Media{{ObjectKey:"photos/region.jpg",ContentType:"image/jpeg",Checksum:"region-sum",CapturedAt:time.Now().UTC().Add(-time.Minute)}}});if err!=nil{t.Fatal(err)}
 other:=domain.Region{ID:"region-other",Name:"外部棉区",Timezone:"Asia/Shanghai",Active:true,CreatedAt:time.Now().UTC()}; outsider:=manager; outsider.ID="manager-other"; outsider.Email="manager-other@example.test"; outsider.RegionID=other.ID; if err:=store.WithinTx(ctx,func(q *repository.Queries)error{if e:=q.CreateRegion(ctx,other);e!=nil{return e}; return q.CreateUser(ctx,outsider)});err!=nil{t.Fatal(err)}
 items,_,err:=svc.ListIncidents(ctx,outsider,repository.IncidentFilter{Limit:20});if err!=nil{t.Fatal(err)}; for _,item:=range items{if item.ID==inc.Incident.ID{t.Fatalf("cross-region incident exposed: %#v",item)}}
}
