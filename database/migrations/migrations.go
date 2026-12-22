package migrations

import "go.laravel.com/db"

var All = []db.Migration{
	{Name: "0001_01_01_000000_create_users_table", Run: createUsersTable},
	{Name: "0001_01_01_000001_create_sessions_table", Run: createSessionsTable},
	{Name: "0001_01_01_000002_create_cache_table", Run: createCacheTable},
	{Name: "0001_01_01_000003_create_jobs_table", Run: createJobsTable},
	{Name: "2026_12_21_000000_create_tidepool_tables", Run: createTidepoolTables},
	{Name: "2026_12_21_100000_create_buckets_table", Run: createBucketsTable},
	{Name: "2026_12_21_100001_add_quotas_to_users_table", Run: addQuotasToUsersTable},
	{Name: "2026_12_21_100002_create_settings_table", Run: createSettingsTable},
	{Name: "2026_12_21_100003_create_invites_table", Run: createInvitesTable},
	{Name: "2026_12_21_200000_rename_after_hooks", Run: renameAfterHooks},
	{Name: "2026_12_21_300000_add_project_lookup_indexes", Run: addProjectLookupIndexes},
	{Name: "2026_12_21_400000_add_schedules_and_jobs", Run: addSchedulesAndJobs},
	{Name: "2026_12_21_400001_create_request_logs_table", Run: createRequestLogsTable},
	{Name: "2026_12_21_500000_create_oauth_tables", Run: createOAuthTables},
	{Name: "2026_12_21_600000_add_features_to_projects", Run: addFeaturesToProjects},
	{Name: "2026_12_21_700000_add_trust_email_to_oauth_connections", Run: addTrustEmailToOAuthConnections},
	{Name: "2026_12_21_800000_add_access_rules_to_buckets", Run: addAccessRulesToBuckets},
	{Name: "2026_12_21_900000_index_logs_by_project_and_time", Run: indexLogsByProjectAndTime},
	{Name: "2026_12_21_900001_move_oauth_to_projects", Run: moveOAuthToProjects},
	{Name: "2026_12_22_000000_add_tests_to_functions", Run: addTestsToFunctions},
}
