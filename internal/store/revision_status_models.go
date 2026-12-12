package store

import "github.com/Open-VCS/VersionLab/internal/revisionstatus"

func revisionStatusCredentialModel() *revisionstatus.Credential { return &revisionstatus.Credential{} }
func revisionStatusReportModel() *revisionstatus.Report         { return &revisionstatus.Report{} }
func requiredRevisionCheckModel() *revisionstatus.RequiredCheck {
	return &revisionstatus.RequiredCheck{}
}

func ciServiceIdentityModel() *revisionstatus.ServiceIdentity {
	return &revisionstatus.ServiceIdentity{}
}
