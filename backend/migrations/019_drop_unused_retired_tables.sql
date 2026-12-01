-- 019_drop_unused_retired_tables.sql
-- Removes 26 disconnected/unused/retired tables (0 production SQL references).
-- 1. Drop any Row-Level Security predicates bound to those tables.
-- 2. Drop any foreign keys referencing or owned by those tables (including FK_Projects_Org).
-- 3. Drop the 26 unused/retired tables.

DECLARE @rlsSql NVARCHAR(MAX) = N'';

SELECT @rlsSql = @rlsSql + N'ALTER SECURITY POLICY '
    + QUOTENAME(OBJECT_SCHEMA_NAME(sp.object_id)) + N'.' + QUOTENAME(sp.name)
    + CASE WHEN p.predicate_type_desc = N'FILTER'
        THEN N' DROP FILTER PREDICATE ON '
        ELSE N' DROP BLOCK PREDICATE ON '
      END
    + QUOTENAME(OBJECT_SCHEMA_NAME(p.target_object_id)) + N'.' + QUOTENAME(OBJECT_NAME(p.target_object_id))
    + CASE WHEN p.operation_desc IS NOT NULL AND LEN(p.operation_desc) > 0
        THEN N' ' + p.operation_desc
        ELSE N''
      END
    + N';' + CHAR(10)
FROM sys.security_predicates p
INNER JOIN sys.security_policies sp ON p.object_id = sp.object_id
WHERE OBJECT_NAME(p.target_object_id) IN (
    N'Activities', N'Activity_Logs', N'Datasets', N'MapAssets', N'MapConfigurations',
    N'MapDrafts', N'MapProjects', N'MapRevisions', N'MapspaceMembers', N'Mapspaces',
    N'OrganizationActivities', N'OrganizationInvitations', N'OrganizationMembers', N'Organizations',
    N'ProjectInvitations', N'topology_rules', N'Unified_Layers', N'Uploads',
    N'User_Application_Settings', N'Workspace_Assets', N'Workspace_Invitations',
    N'Workspace_Members', N'workspace_records', N'Workspace_Sessions', N'WorkspaceDrafts', N'Workspaces'
);

IF LEN(@rlsSql) > 0
    EXEC sp_executesql @rlsSql;

DECLARE @dropSql NVARCHAR(MAX) = N'';

SELECT @dropSql = @dropSql + N'ALTER TABLE '
    + QUOTENAME(OBJECT_SCHEMA_NAME(fk.parent_object_id)) + N'.' + QUOTENAME(OBJECT_NAME(fk.parent_object_id))
    + N' DROP CONSTRAINT ' + QUOTENAME(fk.name) + N';' + CHAR(10)
FROM sys.foreign_keys fk
WHERE OBJECT_NAME(fk.parent_object_id) IN (
    N'Activities', N'Activity_Logs', N'Datasets', N'MapAssets', N'MapConfigurations',
    N'MapDrafts', N'MapProjects', N'MapRevisions', N'MapspaceMembers', N'Mapspaces',
    N'OrganizationActivities', N'OrganizationInvitations', N'OrganizationMembers', N'Organizations',
    N'ProjectInvitations', N'topology_rules', N'Unified_Layers', N'Uploads',
    N'User_Application_Settings', N'Workspace_Assets', N'Workspace_Invitations',
    N'Workspace_Members', N'workspace_records', N'Workspace_Sessions', N'WorkspaceDrafts', N'Workspaces'
)
OR OBJECT_NAME(fk.referenced_object_id) IN (
    N'Activities', N'Activity_Logs', N'Datasets', N'MapAssets', N'MapConfigurations',
    N'MapDrafts', N'MapProjects', N'MapRevisions', N'MapspaceMembers', N'Mapspaces',
    N'OrganizationActivities', N'OrganizationInvitations', N'OrganizationMembers', N'Organizations',
    N'ProjectInvitations', N'topology_rules', N'Unified_Layers', N'Uploads',
    N'User_Application_Settings', N'Workspace_Assets', N'Workspace_Invitations',
    N'Workspace_Members', N'workspace_records', N'Workspace_Sessions', N'WorkspaceDrafts', N'Workspaces'
);

IF LEN(@dropSql) > 0
    EXEC sp_executesql @dropSql;

DROP TABLE IF EXISTS dbo.Activity_Logs;
DROP TABLE IF EXISTS dbo.Activities;
DROP TABLE IF EXISTS dbo.Datasets;
DROP TABLE IF EXISTS dbo.MapAssets;
DROP TABLE IF EXISTS dbo.MapConfigurations;
DROP TABLE IF EXISTS dbo.MapDrafts;
DROP TABLE IF EXISTS dbo.MapProjects;
DROP TABLE IF EXISTS dbo.MapRevisions;
DROP TABLE IF EXISTS dbo.MapspaceMembers;
DROP TABLE IF EXISTS dbo.Mapspaces;
DROP TABLE IF EXISTS dbo.OrganizationActivities;
DROP TABLE IF EXISTS dbo.OrganizationInvitations;
DROP TABLE IF EXISTS dbo.OrganizationMembers;
DROP TABLE IF EXISTS dbo.Organizations;
DROP TABLE IF EXISTS dbo.ProjectInvitations;
DROP TABLE IF EXISTS dbo.topology_rules;
DROP TABLE IF EXISTS dbo.Unified_Layers;
DROP TABLE IF EXISTS dbo.Uploads;
DROP TABLE IF EXISTS dbo.User_Application_Settings;
DROP TABLE IF EXISTS dbo.Workspace_Assets;
DROP TABLE IF EXISTS dbo.Workspace_Invitations;
DROP TABLE IF EXISTS dbo.Workspace_Members;
DROP TABLE IF EXISTS dbo.workspace_records;
DROP TABLE IF EXISTS dbo.Workspace_Sessions;
DROP TABLE IF EXISTS dbo.WorkspaceDrafts;
DROP TABLE IF EXISTS dbo.Workspaces;
