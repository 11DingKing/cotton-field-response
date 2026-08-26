package domain

import "time"

type Role string

const (
	RoleFarmer     Role = "farmer"
	RoleTechnician Role = "technician"
	RoleExpert     Role = "expert"
	RoleManager    Role = "manager"
)

func (r Role) Valid() bool {
	switch r {
	case RoleFarmer, RoleTechnician, RoleExpert, RoleManager:
		return true
	default:
		return false
	}
}

type User struct {
	ID           string    `json:"id"`
	RegionID     string    `json:"region_id"`
	Name         string    `json:"name"`
	Email        string    `json:"email"`
	PasswordHash string    `json:"-"`
	Role         Role      `json:"role"`
	Active       bool      `json:"active"`
	CreatedAt    time.Time `json:"created_at"`
}

type Session struct {
	ID        string
	UserID    string
	TokenHash string
	ExpiresAt time.Time
	RevokedAt *time.Time
	CreatedAt time.Time
}

type Region struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Timezone  string    `json:"timezone"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"created_at"`
}

type Field struct {
	ID        string    `json:"id"`
	RegionID  string    `json:"region_id"`
	FarmerID  string    `json:"farmer_id"`
	Name      string    `json:"name"`
	AreaMu    float64   `json:"area_mu"`
	Latitude  float64   `json:"latitude"`
	Longitude float64   `json:"longitude"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"created_at"`
}

type CropBatch struct {
	ID        string     `json:"id"`
	FieldID   string     `json:"field_id"`
	Variety   string     `json:"variety"`
	Season    string     `json:"season"`
	PlantedAt time.Time  `json:"planted_at"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

type Incident struct {
	ID             string         `json:"id"`
	RegionID       string         `json:"region_id"`
	FieldID        string         `json:"field_id"`
	CropBatchID    string         `json:"crop_batch_id"`
	ReporterID     string         `json:"reporter_id"`
	Status         IncidentStatus `json:"status"`
	Severity       int            `json:"severity"`
	Symptom        string         `json:"symptom"`
	Diagnosis      string         `json:"diagnosis,omitempty"`
	AssignedExpert string         `json:"assigned_expert,omitempty"`
	Version        int64          `json:"version"`
	SubmittedAt    time.Time      `json:"submitted_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
	ClosedAt       *time.Time     `json:"closed_at,omitempty"`
}

type Media struct {
	ID          string    `json:"id"`
	IncidentID  string    `json:"incident_id"`
	UploaderID  string    `json:"uploader_id"`
	ObjectKey   string    `json:"object_key"`
	ContentType string    `json:"content_type"`
	Checksum    string    `json:"checksum"`
	CapturedAt  time.Time `json:"captured_at"`
	CreatedAt   time.Time `json:"created_at"`
}

type Assignment struct {
	ID         string           `json:"id"`
	IncidentID string           `json:"incident_id"`
	ExpertID   string           `json:"expert_id"`
	SlotStart  time.Time        `json:"slot_start"`
	SlotEnd    time.Time        `json:"slot_end"`
	Status     AssignmentStatus `json:"status"`
	CreatedAt  time.Time        `json:"created_at"`
	AcceptedAt *time.Time       `json:"accepted_at,omitempty"`
}

type Consultation struct {
	ID          string     `json:"id"`
	IncidentID  string     `json:"incident_id"`
	ExpertID    string     `json:"expert_id"`
	Seat        int        `json:"seat"`
	Conclusion  string     `json:"conclusion,omitempty"`
	ConfirmedAt *time.Time `json:"confirmed_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

type TreatmentPlan struct {
	ID          string    `json:"id"`
	IncidentID  string    `json:"incident_id"`
	AuthorID    string    `json:"author_id"`
	Instruction string    `json:"instruction"`
	SafetyNote  string    `json:"safety_note"`
	Version     int64     `json:"version"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type Followup struct {
	ID          string     `json:"id"`
	IncidentID  string     `json:"incident_id"`
	ReviewerID  string     `json:"reviewer_id,omitempty"`
	DueAt       time.Time  `json:"due_at"`
	Outcome     string     `json:"outcome,omitempty"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

type AuditEvent struct {
	ID         string    `json:"id"`
	RegionID   string    `json:"region_id"`
	ActorID    string    `json:"actor_id"`
	ObjectType string    `json:"object_type"`
	ObjectID   string    `json:"object_id"`
	Action     string    `json:"action"`
	Result     string    `json:"result"`
	RequestID  string    `json:"request_id"`
	Details    string    `json:"details"`
	CreatedAt  time.Time `json:"created_at"`
}

type OutboxJob struct {
	ID          string     `json:"id"`
	RegionID    string     `json:"region_id"`
	Kind        string     `json:"kind"`
	AggregateID string     `json:"aggregate_id"`
	Payload     string     `json:"payload"`
	Status      JobStatus  `json:"status"`
	Attempts    int        `json:"attempts"`
	MaxAttempts int        `json:"max_attempts"`
	RunAfter    time.Time  `json:"run_after"`
	LeaseUntil  *time.Time `json:"lease_until,omitempty"`
	LastError   string     `json:"last_error,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}
