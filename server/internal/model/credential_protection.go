package model

// CredentialProtection records a successful atomic cutover and detects a
// misconfigured encryption key before new writes can split the key set.
type CredentialProtection struct {
	Purpose  string `json:"-" gorm:"primaryKey;type:text"`
	KeyCheck string `json:"-" gorm:"not null"`
}

// TableName maps the key checks to their versioned migration.
func (CredentialProtection) TableName() string { return "credential_protection_state" }
