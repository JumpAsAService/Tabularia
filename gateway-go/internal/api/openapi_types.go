package api

// The answers of Python routes that this gateway also serves, drawn from their Go types into
// the reference: openapi.json has a component of each name, and gets the properties it lacks.

func init() {
	docSchemas(
		PlanOut{}, AiStatusOut{}, AiPromptOut{}, AiProviderOut{}, AiProviderTestOut{}, AdminTokenOut{},
		AuditEntryOut{}, ActiveSession{}, MeOut{}, BackupOut{}, BannerOut{}, ConnectionOut{},
		ContractOut{}, ContractResultOut{}, ContractSummary{}, DatasourceOut{}, EnginePolicyOut{},
		FlowGroupOut{}, FlowGroupDetail{}, FlowGroupRunOut{}, FlowOut{}, FlowDetail{}, FlowVersionOut{},
		FlowStatsOut{}, PresenceOther{}, PermissionOut{}, PrivacyOut{}, ProjectOut{}, RunOut{},
		RunSearchOut{}, SavedViewOut{}, SearchHit{}, SearchOut{}, ServiceAccountOut{}, SiemOut{},
		SiemTestOut{}, AppInfoOut{}, MemoryOut{}, UserOut{}, WebhookOut{}, DeliveryOut{},
	)
}
