package service
import("context";"testing";"github.com/11DingKing/cotton-field-response/internal/domain")
func TestSubmittedIncidentCannotCloseWithoutDiagnosis(t *testing.T){f:=newServiceFixture(t);defer f.close();r,e:=f.service.SubmitIncident(context.Background(),f.farmer,f.submitInput("close-private"));if e!=nil{t.Fatal(e)};if _,e=f.service.Transition(context.Background(),f.manager,r.Incident.ID,domain.StatusClosed,r.Incident.Version);e==nil{t.Fatal("submitted incident closed without diagnosis")}}
