package service
import("context";"testing";"github.com/11DingKing/cotton-field-response/internal/repository")
func TestAuditListHonorsSmallLimit(t *testing.T){f:=newServiceFixture(t);defer f.close();for i:=0;i<3;i++{_,_,_=f.service.ListIncidents(context.Background(),f.manager,repository.IncidentFilter{Limit:20})};items,e:=f.service.ListAudit(context.Background(),f.manager,"",1);if e!=nil{t.Fatal(e)};if len(items)>1{t.Fatalf("audit limit ignored: %d",len(items))}}
