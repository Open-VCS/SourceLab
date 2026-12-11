package store

// WebPolicyAcceptance is one explicit acknowledgement of the exact published
// document. A repeated acceptance does not replace the original timestamp.
type WebPolicyAcceptance struct {
	UserID     string `gorm:"type:varchar(36);primaryKey"`
	Revision   string `gorm:"type:varchar(64);primaryKey"`
	AcceptedAt int64  `gorm:"not null;autoCreateTime:false"`
}

func (WebPolicyAcceptance) TableName() string { return "web_policy_acceptances" }
