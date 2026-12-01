# API Route Inventory

**Generated from `backend/api/router.go`** | Total handler dispatch points: **272**

Note: `Router.ServeHTTP` strips `/api/v1` and `/api` prefixes (`cleanPath` / `cleanProcPath`), so most routes accept `/api/v1/...`, `/api/...`, and non-`/api` aliases.

| Route ID | Line | Method | Matched Path / Prefix | Handler | Auth Mode |
|---|---|---|---|---|---|
| `RTE-001` | `router.go:182` | `GET/POST (see router)` | `` | `rt.middleware.CORS` | Auth Required |
| `RTE-002` | `router.go:209` | `GET/POST (see router)` | `/api/auth/resend-verification` | `rt.authH.ResendVerification` | Auth Required |
| `RTE-003` | `router.go:213` | `GET/POST (see router)` | `/api/auth/verify-email` | `rt.profileH.VerifyEmail` | Auth Required |
| `RTE-004` | `router.go:224` | `GET/POST (see router)` | `/api/profile` | `rt.profileH.Profile` | Auth Required |
| `RTE-005` | `router.go:226` | `GET/POST (see router)` | `/api/profile` | `rt.profileH.Dashboard` | Auth Required |
| `RTE-006` | `router.go:228` | `GET/POST (see router)` | `/api/profile` | `rt.profileH.Files` | Auth Required |
| `RTE-007` | `router.go:230` | `GET/POST (see router)` | `/api/profile` | `rt.profileH.Avatar` | Auth Required |
| `RTE-008` | `router.go:232` | `GET/POST (see router)` | `/api/profile` | `rt.profileH.Password` | Auth Required |
| `RTE-009` | `router.go:234` | `GET/POST (see router)` | `/api/profile` | `rt.profileH.EmailChange` | Auth Required |
| `RTE-010` | `router.go:239` | `GET/POST (see router)` | `/api/profile/files/` | `rt.profileH.FileItem` | Auth Required |
| `RTE-011` | `router.go:247` | `GET/POST (see router)` | `/api/auth/otp/send` | `rt.authH.SendOTP` | Auth Required |
| `RTE-012` | `router.go:251` | `GET/POST (see router)` | `/api/auth/otp/verify` | `rt.authH.VerifyOTP` | Auth Required |
| `RTE-013` | `router.go:255` | `GET/POST (see router)` | `/api/auth/test-login` | `rt.authH.TestLogin` | Auth Required |
| `RTE-014` | `router.go:259` | `GET/POST (see router)` | `/api/auth/register` | `rt.authH.Register` | Auth Required |
| `RTE-015` | `router.go:263` | `GET/POST (see router)` | `/api/auth/login` | `rt.authH.Login` | Auth Required |
| `RTE-016` | `router.go:267` | `GET/POST (see router)` | `/api/auth/logout` | `rt.authH.Logout` | Auth Required |
| `RTE-017` | `router.go:276` | `GET/POST (see router)` | `/api/auth/me` | `rt.authH.Me` | Auth Required |
| `RTE-018` | `router.go:285` | `GET/POST (see router)` | `/api/share/` | `rt.mapsH.ResolveShareLink` | Auth Required |
| `RTE-019` | `router.go:305` | `GET/POST (see router)` | `/api/export/custom-local-tiles` | `rt.publishH.ExportCustomLocalTiles` | Auth Required |
| `RTE-020` | `router.go:311` | `Post` | `/api/publish` | `rt.publishH.Publish` | Auth Required |
| `RTE-021` | `router.go:315` | `Get` | `/api/publish` | `rt.publishH.ListPublished` | Auth Required |
| `RTE-022` | `router.go:325` | `GET/POST (see router)` | `/api/publish/` | `rt.publishH.Revoke` | Auth Required |
| `RTE-023` | `router.go:329` | `GET/POST (see router)` | `/api/publish/` | `rt.publishH.Revoke` | Auth Required |
| `RTE-024` | `router.go:336` | `GET/POST (see router)` | `/api/published-maps/` | `rt.publishH.GetPublishedMap` | Auth Required |
| `RTE-025` | `router.go:346` | `GET/POST (see router)` | `/tiles/` | `rt.publishH.GetLayerMetadata` | Auth Required |
| `RTE-026` | `router.go:351` | `GET/POST (see router)` | `/tiles/` | `rt.publishH.ServeCompositeTile` | Auth Required |
| `RTE-027` | `router.go:356` | `GET/POST (see router)` | `/tiles/` | `rt.publishH.ServePublishedTile` | Auth Required |
| `RTE-028` | `router.go:365` | `GET/POST (see router)` | `/static/maplibre/` | `rt.publishH.ServeStaticMapLibre` | Auth Required |
| `RTE-029` | `router.go:373` | `GET/POST (see router)` | `/maps/` | `rt.publishH.GetStyleJSON` | Auth Required |
| `RTE-030` | `router.go:377` | `GET/POST (see router)` | `/maps/` | `rt.publishH.DownloadPublishedPBF` | Auth Required |
| `RTE-031` | `router.go:381` | `Post` | `/maps/` | `rt.publishH.Publish` | Auth Required |
| `RTE-032` | `router.go:385` | `Get` | `/maps/` | `rt.publishH.ListPublished` | Auth Required |
| `RTE-033` | `router.go:389` | `GET/POST (see router)` | `/api/` | `rt.publishH.GetPublishedMap` | Auth Required |
| `RTE-034` | `router.go:400` | `Get` | `/api/map-invitations/` | `rt.mapsH.GetInvitation` | Auth Required |
| `RTE-035` | `router.go:412` | `Get` | `/api/map-invitations/` | `rt.mapsH.AcceptInvitation` | Auth Required |
| `RTE-036` | `router.go:416` | `Get` | `/api/map-invitations/` | `rt.mapsH.DeclineInvitation` | Auth Required |
| `RTE-037` | `router.go:431` | `Get` | `/api/user/files` | `rt.mapsH.ListUserFiles` | Auth Required |
| `RTE-038` | `router.go:442` | `Delete` | `/api/user/files/` | `rt.mapsH.DeleteUserFile` | Auth Required |
| `RTE-039` | `router.go:450` | `GET/POST (see router)` | `/api/map-views` | `rt.baseLayerH.ListMapViews` | Auth Required |
| `RTE-040` | `router.go:455` | `GET/POST (see router)` | `/api/map-views` | `rt.baseLayerH.GetMapView` | Auth Required |
| `RTE-041` | `router.go:467` | `GET/POST (see router)` | `/api/base-layers` | `rt.baseLayerH.ListOrCreateBaseLayers` | Auth Required |
| `RTE-042` | `router.go:473` | `GET/POST (see router)` | `/api/base-layers` | `rt.baseLayerH.BaseLayerItem` | Auth Required |
| `RTE-043` | `router.go:479` | `GET/POST (see router)` | `/api/base-layers` | `rt.baseLayerH.BaseLayerPreview` | Auth Required |
| `RTE-044` | `router.go:482` | `GET/POST (see router)` | `/api/base-layers` | `rt.baseLayerH.ValidateBaseLayer` | Auth Required |
| `RTE-045` | `router.go:496` | `GET/POST (see router)` | `/api/base-layers` | `rt.wsRegH.InspectDatasetPost` | Auth Required |
| `RTE-046` | `router.go:517` | `GET/POST (see router)` | `/api/workspaces/` | `rt.baseLayerH.WorkspaceBaseLayer` | Auth Required |
| `RTE-047` | `router.go:522` | `GET/POST (see router)` | `/api/workspaces/` | `rt.baseLayerH.WorkspaceMapView` | Auth Required |
| `RTE-048` | `router.go:528` | `GET/POST (see router)` | `/api/workspaces/` | `rt.wsRegH.WorkspaceLayers` | Auth Required |
| `RTE-049` | `router.go:534` | `GET/POST (see router)` | `/api/workspaces/` | `rt.wsRegH.WorkspaceLayersOrder` | Auth Required |
| `RTE-050` | `router.go:537` | `GET/POST (see router)` | `/api/workspaces/` | `rt.wsRegH.WorkspaceLayersVisibility` | Auth Required |
| `RTE-051` | `router.go:540` | `GET/POST (see router)` | `/api/workspaces/` | `rt.wsRegH.WorkspaceLayerItem` | Auth Required |
| `RTE-052` | `router.go:545` | `GET/POST (see router)` | `/api/workspaces/` | `rt.wsRegH.WorkspaceLayerFeatures` | Auth Required |
| `RTE-053` | `router.go:549` | `GET/POST (see router)` | `/api/workspaces/` | `rt.wsRegH.WorkspaceLayerFeatureItem` | Auth Required |
| `RTE-054` | `router.go:553` | `GET/POST (see router)` | `/api/workspaces/` | `rt.wsRegH.WorkspaceLayerFeatureItem` | Auth Required |
| `RTE-055` | `router.go:560` | `GET/POST (see router)` | `/api/workspaces/` | `rt.wsRegH.WorkspaceRecords` | Auth Required |
| `RTE-056` | `router.go:566` | `GET/POST (see router)` | `/api/workspaces/` | `rt.wsRegH.WorkspaceRecordCounts` | Auth Required |
| `RTE-057` | `router.go:569` | `GET/POST (see router)` | `/api/workspaces/` | `rt.wsRegH.WorkspaceRecordSchema` | Auth Required |
| `RTE-058` | `router.go:572` | `GET/POST (see router)` | `/api/workspaces/` | `rt.wsRegH.WorkspaceRecordsExport` | Auth Required |
| `RTE-059` | `router.go:575` | `GET/POST (see router)` | `/api/workspaces/` | `rt.wsRegH.WorkspaceRecordItem` | Auth Required |
| `RTE-060` | `router.go:583` | `GET/POST (see router)` | `/api/workspaces/` | `rt.wsRegH.WorkspaceRasters` | Auth Required |
| `RTE-061` | `router.go:587` | `GET/POST (see router)` | `/api/workspaces/` | `rt.wsRegH.WorkspaceRasterItem` | Auth Required |
| `RTE-062` | `router.go:604` | `GET/POST (see router)` | `/api/maps/from-configuration` | `rt.mapsH.CreateMapFromConfiguration` | Auth Required |
| `RTE-063` | `router.go:614` | `Get` | `/api/maps` | `rt.mapsH.ListMaps` | Auth Required |
| `RTE-064` | `router.go:618` | `Post` | `/api/maps` | `rt.mapsH.CreateMap` | Auth Required |
| `RTE-065` | `router.go:633` | `Get` | `/api/maps` | `rt.mapsH.GetMap` | Auth Required |
| `RTE-066` | `router.go:637` | `Put` | `/api/maps` | `rt.mapsH.UpdateMap` | Auth Required |
| `RTE-067` | `router.go:641` | `Delete` | `/api/maps` | `rt.mapsH.DeleteMap` | Auth Required |
| `RTE-068` | `router.go:653` | `Get` | `/api/maps` | `rt.mapsH.GetLock` | Auth Required |
| `RTE-069` | `router.go:662` | `Post` | `/api/maps` | `rt.mapsH.AcquireLock` | Auth Required |
| `RTE-070` | `router.go:666` | `Delete` | `/api/maps` | `rt.mapsH.ReleaseLock` | Auth Required |
| `RTE-071` | `router.go:676` | `Post` | `/api/maps` | `rt.mapsH.RenewLock` | Auth Required |
| `RTE-072` | `router.go:689` | `Post` | `/api/maps` | `rt.mapsH.SaveMapConfig` | Auth Required |
| `RTE-073` | `router.go:693` | `Post` | `/api/maps` | `rt.mapsH.RecordRecentMap` | Auth Required |
| `RTE-074` | `router.go:698` | `Post` | `/api/maps` | `rt.mapsH.SaveMapToLibrary` | Auth Required |
| `RTE-075` | `router.go:702` | `Delete` | `/api/maps` | `rt.mapsH.RemoveMapFromLibrary` | Auth Required |
| `RTE-076` | `router.go:708` | `Get` | `/api/maps` | `rt.mapsH.ListRevisions` | Auth Required |
| `RTE-077` | `router.go:712` | `Post` | `/api/maps` | `rt.mapsH.RestoreRevision` | Auth Required |
| `RTE-078` | `router.go:717` | `Post` | `/api/maps` | `rt.mapsH.InviteToMap` | Auth Required |
| `RTE-079` | `router.go:722` | `Get` | `/api/maps` | `rt.mapsH.ListShares` | Auth Required |
| `RTE-080` | `router.go:728` | `Patch` | `/api/maps` | `rt.mapsH.UpdateSharePermission` | Auth Required |
| `RTE-081` | `router.go:732` | `Delete` | `/api/maps` | `rt.mapsH.RevokeShare` | Auth Required |
| `RTE-082` | `router.go:740` | `Post` | `/api/maps` | `rt.mapsH.CreateShareLink` | Auth Required |
| `RTE-083` | `router.go:744` | `Get` | `/api/maps` | `rt.mapsH.ListShareLinks` | Auth Required |
| `RTE-084` | `router.go:749` | `Delete` | `/api/maps` | `rt.mapsH.RevokeShareLink` | Auth Required |
| `RTE-085` | `router.go:756` | `Get` | `/api/maps` | `rt.gisH.GetLayers` | Auth Required |
| `RTE-086` | `router.go:760` | `Post` | `/api/maps` | `rt.gisH.CreateLayer` | Auth Required |
| `RTE-087` | `router.go:765` | `Put` | `/api/maps` | `rt.gisH.ReorderLayers` | Auth Required |
| `RTE-088` | `router.go:770` | `Post` | `/api/maps` | `rt.gisH.CreateLayerGroup` | Auth Required |
| `RTE-089` | `router.go:787` | `Get` | `/maps/` | `rt.gisH.GetLayers` | Auth Required |
| `RTE-090` | `router.go:791` | `Post` | `/maps/` | `rt.gisH.CreateLayer` | Auth Required |
| `RTE-091` | `router.go:796` | `Put` | `/maps/` | `rt.gisH.ReorderLayers` | Auth Required |
| `RTE-092` | `router.go:801` | `Post` | `/maps/` | `rt.gisH.CreateLayerGroup` | Auth Required |
| `RTE-093` | `router.go:815` | `Get` | `/api/projects` | `rt.projectsH.List` | Auth Required |
| `RTE-094` | `router.go:819` | `Post` | `/api/projects` | `rt.projectsH.Create` | Auth Required |
| `RTE-095` | `router.go:830` | `GET/POST (see router)` | `/api/projects/shared` | `rt.projectsH.ListShared` | Auth Required |
| `RTE-096` | `router.go:840` | `GET/POST (see router)` | `/api/projects/invitations` | `rt.projectsH.ListInvitations` | Auth Required |
| `RTE-097` | `router.go:857` | `GET/POST (see router)` | `/api/projects/invitations/` | `rt.projectsH.RespondInvitation` | Auth Required |
| `RTE-098` | `router.go:877` | `Get` | `/api/projects/` | `rt.projectsH.Get` | Auth Required |
| `RTE-099` | `router.go:881` | `Patch` | `/api/projects/` | `rt.projectsH.Update` | Auth Required |
| `RTE-100` | `router.go:885` | `Delete` | `/api/projects/` | `rt.projectsH.Delete` | Auth Required |
| `RTE-101` | `router.go:895` | `Post` | `/api/projects/` | `rt.projectsH.Share` | Auth Required |
| `RTE-102` | `router.go:900` | `Get` | `/api/projects/` | `rt.projectsH.ListMembers` | Auth Required |
| `RTE-103` | `router.go:905` | `Get` | `/api/projects/` | `rt.projectsH.ListActivities` | Auth Required |
| `RTE-104` | `router.go:910` | `Post` | `/api/projects/` | `rt.projectsH.Leave` | Auth Required |
| `RTE-105` | `router.go:920` | `Patch` | `/api/projects/` | `rt.projectsH.UpdateMemberRole` | Auth Required |
| `RTE-106` | `router.go:924` | `Delete` | `/api/projects/` | `rt.projectsH.RemoveMember` | Auth Required |
| `RTE-107` | `router.go:938` | `Get` | `/api/invitations` | `rt.projRepo.ListPendingInvitations` | Auth Required |
| `RTE-108` | `router.go:965` | `Post` | `/api/invitations/` | `rt.projRepo.RespondInvitation` | Auth Required |
| `RTE-109` | `router.go:978` | `GET/POST (see router)` | `/api/workspace/session/start` | `rt.repo.CreateSession` | Auth Required |
| `RTE-110` | `router.go:989` | `GET/POST (see router)` | `/api/workspace/session/end` | `rt.repo.DeleteSession` | Auth Required |
| `RTE-111` | `router.go:1000` | `Get` | `/sessions` | `rt.repo.ListSessions` | Auth Required |
| `RTE-112` | `router.go:1008` | `Post` | `/sessions` | `rt.repo.CreateSession` | Auth Required |
| `RTE-113` | `router.go:1024` | `GET/POST (see router)` | `/sessions/current` | `rt.repo.GetSession` | Auth Required |
| `RTE-114` | `router.go:1040` | `Delete` | `/sessions/current/end` | `rt.repo.DeleteSession` | Auth Required |
| `RTE-115` | `router.go:1056` | `Get` | `/sessions/` | `rt.repo.GetSession` | Auth Required |
| `RTE-116` | `router.go:1069` | `Delete` | `/sessions/` | `rt.repo.DeleteSession` | Auth Required |
| `RTE-117` | `router.go:1079` | `Post` | `/sessions/` | `rt.repo.DeleteSession` | Auth Required |
| `RTE-118` | `router.go:1089` | `Post` | `/sessions/` | `rt.repo.GetSession` | Auth Required |
| `RTE-119` | `router.go:1115` | `GET/POST (see router)` | `/upload` | `rt.uploadH.UploadFile` | Auth Required |
| `RTE-120` | `router.go:1119` | `GET/POST (see router)` | `/map-projects/inspect` | `rt.uploadH.InspectProjectPackage` | Auth Required |
| `RTE-121` | `router.go:1123` | `GET/POST (see router)` | `/map-projects/import` | `rt.uploadH.ReopenProject` | Auth Required |
| `RTE-122` | `router.go:1127` | `GET/POST (see router)` | `/datasets/inspect-archive` | `rt.uploadH.InspectArchive` | Auth Required |
| `RTE-123` | `router.go:1131` | `GET/POST (see router)` | `/datasets/import-archive-selected` | `rt.uploadH.ImportArchiveSelected` | Auth Required |
| `RTE-124` | `router.go:1135` | `GET/POST (see router)` | `/datasets/import-pdf-pages` | `rt.uploadH.ImportPdfPages` | Auth Required |
| `RTE-125` | `router.go:1144` | `GET/POST (see router)` | `/documents/` | `rt.uploadH.GetPdfThumbnail` | Auth Required |
| `RTE-126` | `router.go:1151` | `GET/POST (see router)` | `/datasets` | `rt.datasetsH.List` | Auth Required |
| `RTE-127` | `router.go:1159` | `Put` | `/control-points/` | `rt.georefH.UpdateControlPoint` | Auth Required |
| `RTE-128` | `router.go:1163` | `Delete` | `/control-points/` | `rt.georefH.DeleteControlPoint` | Auth Required |
| `RTE-129` | `router.go:1172` | `Get` | `/icon-points/` | `rt.datasetsH.GetIconPoint` | Auth Required |
| `RTE-130` | `router.go:1176` | `Put` | `/icon-points/` | `rt.datasetsH.UpdateIconPoint` | Auth Required |
| `RTE-131` | `router.go:1180` | `Delete` | `/icon-points/` | `rt.datasetsH.DeleteIconPoint` | Auth Required |
| `RTE-132` | `router.go:1199` | `Get` | `/datasets/` | `rt.datasetsH.Get` | Auth Required |
| `RTE-133` | `router.go:1203` | `Patch` | `/datasets/` | `rt.gisH.RenameDataset` | Auth Required |
| `RTE-134` | `router.go:1216` | `Delete` | `/datasets/` | `rt.datasetsH.Delete` | Auth Required |
| `RTE-135` | `router.go:1223` | `Delete` | `/datasets/` | `rt.exportH.GetProgress` | Auth Required |
| `RTE-136` | `router.go:1227` | `Delete` | `/datasets/` | `rt.exportH.CancelExport` | Auth Required |
| `RTE-137` | `router.go:1231` | `Delete` | `/datasets/` | `rt.exportH.Export` | Auth Required |
| `RTE-138` | `router.go:1240` | `Delete` | `/datasets/` | `rt.datasetsH.SourceImage` | Auth Required |
| `RTE-139` | `router.go:1244` | `Post` | `/datasets/` | `rt.gisH.InspectDataset` | Auth Required |
| `RTE-140` | `router.go:1249` | `Get` | `/datasets/` | `rt.gisH.GetDatasetMetadata` | Auth Required |
| `RTE-141` | `router.go:1254` | `Get` | `/datasets/` | `rt.gisH.GetDatasetLayers` | Auth Required |
| `RTE-142` | `router.go:1259` | `Post` | `/datasets/` | `rt.gisH.ReprojectDataset` | Auth Required |
| `RTE-143` | `router.go:1269` | `Post` | `/datasets/` | `rt.gisH.GetDatasetLayers` | Auth Required |
| `RTE-144` | `router.go:1272` | `Post` | `/datasets/` | `rt.datasetsH.ListLayers` | Auth Required |
| `RTE-145` | `router.go:1276` | `Get` | `/datasets/` | `rt.georefH.ListControlPoints` | Auth Required |
| `RTE-146` | `router.go:1280` | `Post` | `/datasets/` | `rt.georefH.CreateControlPoint` | Auth Required |
| `RTE-147` | `router.go:1285` | `Get` | `/datasets/` | `rt.datasetsH.ListIconPoints` | Auth Required |
| `RTE-148` | `router.go:1289` | `Post` | `/datasets/` | `rt.datasetsH.CreateIconPoint` | Auth Required |
| `RTE-149` | `router.go:1293` | `Post` | `/datasets/` | `rt.datasetsH.GetWorkspace` | Auth Required |
| `RTE-150` | `router.go:1297` | `Get` | `/datasets/` | `rt.repo.GetMapProject` | Auth Required |
| `RTE-151` | `router.go:1316` | `Put` | `/datasets/` | `rt.repo.SaveMapProject` | Auth Required |
| `RTE-152` | `router.go:1322` | `Get` | `/datasets/` | `rt.datasetsH.GetBackgroundRemoval` | Auth Required |
| `RTE-153` | `router.go:1326` | `Post` | `/datasets/` | `rt.datasetsH.HandleBackgroundRemoval` | Auth Required |
| `RTE-154` | `router.go:1331` | `Get` | `/datasets/` | `rt.datasetsH.GetRasterTransform` | Auth Required |
| `RTE-155` | `router.go:1335` | `Post` | `/datasets/` | `rt.datasetsH.HandleRasterTransform` | Auth Required |
| `RTE-156` | `router.go:1339` | `Post` | `/datasets/` | `rt.georefH.Georeference` | Auth Required |
| `RTE-157` | `router.go:1342` | `Post` | `/datasets/` | `rt.datasetsH.GetInspection` | Auth Required |
| `RTE-158` | `router.go:1345` | `Post` | `/datasets/` | `rt.datasetsH.HandleEnhancement` | Auth Required |
| `RTE-159` | `router.go:1348` | `Post` | `/datasets/` | `rt.datasetsH.HandleOCR` | Auth Required |
| `RTE-160` | `router.go:1351` | `Post` | `/datasets/` | `rt.datasetsH.GetVectors` | Auth Required |
| `RTE-161` | `router.go:1354` | `Post` | `/datasets/` | `rt.datasetsH.HandleGenerateTiles` | Auth Required |
| `RTE-162` | `router.go:1357` | `Post` | `/datasets/` | `rt.datasetsH.HandleAnnotations` | Auth Required |
| `RTE-163` | `router.go:1363` | `Post` | `/datasets/` | `rt.datasetsH.HandleAnnotationItem` | Auth Required |
| `RTE-164` | `router.go:1368` | `Post` | `/datasets/` | `rt.datasetsH.ServeTile` | Auth Required |
| `RTE-165` | `router.go:1378` | `Post` | `/datasets/` | `rt.datasetsH.ServeVectorTileAsset` | Auth Required |
| `RTE-166` | `router.go:1382` | `Post` | `/datasets/` | `rt.datasetsH.ServeVectorTile` | Auth Required |
| `RTE-167` | `router.go:1389` | `Post` | `/datasets/` | `rt.datasetsH.ServeTile` | Auth Required |
| `RTE-168` | `router.go:1393` | `Post` | `/datasets/` | `rt.datasetsH.ServeTile` | Auth Required |
| `RTE-169` | `router.go:1399` | `Post` | `/datasets/` | `rt.datasetsH.ServeTile` | Auth Required |
| `RTE-170` | `router.go:1407` | `Post` | `/datasets/` | `rt.datasetsH.GetWorkspaceRecords` | Auth Required |
| `RTE-171` | `router.go:1410` | `Post` | `/datasets/` | `rt.datasetsH.PatchWorkspaceState` | Auth Required |
| `RTE-172` | `router.go:1414` | `Post` | `/datasets/` | `rt.datasetsH.AttachWorkspaceMember` | Auth Required |
| `RTE-173` | `router.go:1420` | `Patch` | `/datasets/` | `rt.datasetsH.PatchWorkspaceMember` | Auth Required |
| `RTE-174` | `router.go:1424` | `Delete` | `/datasets/` | `rt.datasetsH.DetachWorkspaceMember` | Auth Required |
| `RTE-175` | `router.go:1433` | `Delete` | `/datasets/` | `rt.datasetsH.UpdateLayer` | Auth Required |
| `RTE-176` | `router.go:1444` | `GET/POST (see router)` | `/viewscape/` | `rt.datasetsH.ServeTile` | Auth Required |
| `RTE-177` | `router.go:1452` | `Get` | `/buildings` | `rt.datasetsH.ListBuildings` | Auth Required |
| `RTE-178` | `router.go:1456` | `Post` | `/buildings` | `rt.datasetsH.CreateBuilding` | Auth Required |
| `RTE-179` | `router.go:1472` | `Get` | `/buildings/` | `rt.datasetsH.GetBuilding` | Auth Required |
| `RTE-180` | `router.go:1476` | `Put` | `/buildings/` | `rt.datasetsH.UpdateBuilding` | Auth Required |
| `RTE-181` | `router.go:1480` | `Delete` | `/buildings/` | `rt.datasetsH.DeleteBuilding` | Auth Required |
| `RTE-182` | `router.go:1487` | `Post` | `/buildings/` | `rt.datasetsH.PropagateBuildingGeoreferenceHandler` | Auth Required |
| `RTE-183` | `router.go:1495` | `Post` | `/buildings/` | `rt.datasetsH.AddBuildingFloor` | Auth Required |
| `RTE-184` | `router.go:1502` | `Put` | `/buildings/` | `rt.datasetsH.UpdateBuildingFloor` | Auth Required |
| `RTE-185` | `router.go:1506` | `Delete` | `/buildings/` | `rt.datasetsH.DeleteBuildingFloor` | Auth Required |
| `RTE-186` | `router.go:1515` | `GET/POST (see router)` | `/icons` | `rt.datasetsH.ListIcons` | Auth Required |
| `RTE-187` | `router.go:1520` | `GET/POST (see router)` | `/icons/` | `rt.datasetsH.GetIcon` | Auth Required |
| `RTE-188` | `router.go:1525` | `GET/POST (see router)` | `/api/icons/` | `rt.datasetsH.GetIcon` | Auth Required |
| `RTE-189` | `router.go:1534` | `GET/POST (see router)` | `/api/exports/` | `rt.exportH.Download` | Auth Required |
| `RTE-190` | `router.go:1541` | `GET/POST (see router)` | `/api/exports/` | `rt.exportH.GetProgress` | Auth Required |
| `RTE-191` | `router.go:1548` | `GET/POST (see router)` | `/api/exports/` | `rt.exportH.CancelExport` | Auth Required |
| `RTE-192` | `router.go:1574` | `GET/POST (see router)` | `/layers/` | `rt.gisH.GetLayer` | Auth Required |
| `RTE-193` | `router.go:1577` | `GET/POST (see router)` | `/layers/` | `rt.gisH.UpdateLayer` | Auth Required |
| `RTE-194` | `router.go:1580` | `GET/POST (see router)` | `/layers/` | `rt.gisH.DeleteLayer` | Auth Required |
| `RTE-195` | `router.go:1590` | `Patch` | `/layers/` | `rt.gisH.UpdateLayerVisibility` | Auth Required |
| `RTE-196` | `router.go:1595` | `Patch` | `/layers/` | `rt.gisH.UpdateLayerOpacity` | Auth Required |
| `RTE-197` | `router.go:1600` | `Post` | `/layers/` | `rt.gisH.DuplicateLayer` | Auth Required |
| `RTE-198` | `router.go:1605` | `Get` | `/layers/` | `rt.gisH.GetFeatures` | Auth Required |
| `RTE-199` | `router.go:1609` | `Post` | `/layers/` | `rt.gisH.CreateFeature` | Auth Required |
| `RTE-200` | `router.go:1614` | `Get` | `/layers/` | `rt.gisH.GetAttributeTable` | Auth Required |
| `RTE-201` | `router.go:1619` | `Post` | `/layers/` | `rt.gisH.AddAttributeField` | Auth Required |
| `RTE-202` | `router.go:1624` | `Get` | `/layers/` | `rt.gisH.GetLayerStyle` | Auth Required |
| `RTE-203` | `router.go:1628` | `Put` | `/layers/` | `rt.gisH.UpdateLayerStyle` | Auth Required |
| `RTE-204` | `router.go:1632` | `Delete` | `/layers/` | `rt.gisH.DeleteLayerStyle` | Auth Required |
| `RTE-205` | `router.go:1640` | `Delete` | `/layers/` | `rt.gisH.DeleteAttributeField` | Auth Required |
| `RTE-206` | `router.go:1647` | `Post` | `/layers/` | `rt.gisH.FilterAttributes` | Auth Required |
| `RTE-207` | `router.go:1652` | `Post` | `/layers/` | `rt.gisH.CalculateField` | Auth Required |
| `RTE-208` | `router.go:1657` | `Get` | `/layers/` | `rt.gisH.ExportAttributes` | Auth Required |
| `RTE-209` | `router.go:1663` | `Post` | `/layers/` | `rt.gisH.ValidateLayerStyle` | Auth Required |
| `RTE-210` | `router.go:1675` | `Patch` | `/layer-groups/` | `rt.gisH.UpdateLayerGroup` | Auth Required |
| `RTE-211` | `router.go:1679` | `Delete` | `/layer-groups/` | `rt.gisH.DeleteLayerGroup` | Auth Required |
| `RTE-212` | `router.go:1687` | `Post` | `/layer-groups/` | `rt.gisH.MergeFeatures` | Auth Required |
| `RTE-213` | `router.go:1691` | `Post` | `/layer-groups/` | `rt.gisH.ValidateGeometry` | Auth Required |
| `RTE-214` | `router.go:1695` | `Post` | `/layer-groups/` | `rt.gisH.SnapGeometry` | Auth Required |
| `RTE-215` | `router.go:1707` | `GET/POST (see router)` | `/features/` | `rt.gisH.GetFeature` | Auth Required |
| `RTE-216` | `router.go:1710` | `GET/POST (see router)` | `/features/` | `rt.gisH.UpdateFeature` | Auth Required |
| `RTE-217` | `router.go:1713` | `GET/POST (see router)` | `/features/` | `rt.gisH.DeleteFeature` | Auth Required |
| `RTE-218` | `router.go:1721` | `Post` | `/features/` | `rt.gisH.SplitFeature` | Auth Required |
| `RTE-219` | `router.go:1726` | `Patch` | `/features/` | `rt.gisH.UpdateFeatureAttributes` | Auth Required |
| `RTE-220` | `router.go:1731` | `Get` | `/features/` | `rt.gisH.GetFeatureHistory` | Auth Required |
| `RTE-221` | `router.go:1740` | `Get` | `/features/` | `rt.gisH.ListSupportedCRS` | Auth Required |
| `RTE-222` | `router.go:1746` | `Get` | `/crs/` | `rt.gisH.GetCRSInfo` | Auth Required |
| `RTE-223` | `router.go:1753` | `Post` | `/crs/` | `rt.gisH.ValidateSpatialQuery` | Auth Required |
| `RTE-224` | `router.go:1757` | `Post` | `/crs/` | `rt.gisH.ExecuteSpatialQuery` | Auth Required |
| `RTE-225` | `router.go:1763` | `Get` | `/crs/` | `rt.gisH.GetSavedQueries` | Auth Required |
| `RTE-226` | `router.go:1767` | `Post` | `/crs/` | `rt.gisH.SaveSpatialQuery` | Auth Required |
| `RTE-227` | `router.go:1774` | `Delete` | `/spatial-queries/` | `rt.gisH.DeleteSpatialQuery` | Auth Required |
| `RTE-228` | `router.go:1806` | `Get` | `/processing/algorithms` | `rt.procH.GetAlgorithms` | Auth Required |
| `RTE-229` | `router.go:1812` | `Get` | `/processing/algorithms/` | `rt.procH.GetAlgorithmDetails` | Auth Required |
| `RTE-230` | `router.go:1817` | `Post` | `/processing/validate` | `rt.procH.ValidateProcessingRequest` | Auth Required |
| `RTE-231` | `router.go:1821` | `Post` | `/processing/execute` | `rt.procH.ExecuteProcessingJob` | Auth Required |
| `RTE-232` | `router.go:1826` | `Get` | `/processing/presets` | `rt.procH.ListPresets` | Auth Required |
| `RTE-233` | `router.go:1830` | `Post` | `/processing/presets` | `rt.procH.SavePreset` | Auth Required |
| `RTE-234` | `router.go:1837` | `Delete` | `/processing/presets/` | `rt.procH.DeletePreset` | Auth Required |
| `RTE-235` | `router.go:1844` | `Post` | `/analysis/buffer` | `rt.procH.BufferAnalysis` | Auth Required |
| `RTE-236` | `router.go:1850` | `Get` | `/analysis/buffer/` | `rt.procH.GetBufferJob` | Auth Required |
| `RTE-237` | `router.go:1857` | `Post` | `/analysis/intersection` | `rt.procH.OverlayAnalysis` | Auth Required |
| `RTE-238` | `router.go:1861` | `Post` | `/analysis/union` | `rt.procH.OverlayAnalysis` | Auth Required |
| `RTE-239` | `router.go:1865` | `Post` | `/analysis/difference` | `rt.procH.OverlayAnalysis` | Auth Required |
| `RTE-240` | `router.go:1869` | `Post` | `/analysis/clip` | `rt.procH.OverlayAnalysis` | Auth Required |
| `RTE-241` | `router.go:1873` | `Post` | `/analysis/dissolve` | `rt.procH.DissolveAnalysis` | Auth Required |
| `RTE-242` | `router.go:1877` | `Post` | `/analysis/symmetrical-difference` | `rt.procH.OverlayAnalysis` | Auth Required |
| `RTE-243` | `router.go:1883` | `Post` | `/analysis/spatial-join` | `rt.procH.SpatialJoin` | Auth Required |
| `RTE-244` | `router.go:1889` | `Post` | `/analysis/proximity` | `rt.procH.ProximityAnalysis` | Auth Required |
| `RTE-245` | `router.go:1893` | `Post` | `/analysis/distance-matrix` | `rt.procH.ProximityAnalysis` | Auth Required |
| `RTE-246` | `router.go:1897` | `Post` | `/analysis/nearest-facility` | `rt.procH.ProximityAnalysis` | Auth Required |
| `RTE-247` | `router.go:1903` | `Post` | `/analysis/heatmap` | `rt.procH.HeatmapGeneration` | Auth Required |
| `RTE-248` | `router.go:1909` | `Post` | `/raster/clip` | `rt.procH.RasterClip` | Auth Required |
| `RTE-249` | `router.go:1913` | `Post` | `/raster/reproject` | `rt.procH.RasterReproject` | Auth Required |
| `RTE-250` | `router.go:1917` | `Post` | `/raster/resample` | `rt.procH.RasterResample` | Auth Required |
| `RTE-251` | `router.go:1921` | `Post` | `/raster/calculator` | `rt.procH.RasterCalculator` | Auth Required |
| `RTE-252` | `router.go:1925` | `Post` | `/raster/align` | `rt.procH.RasterAlign` | Auth Required |
| `RTE-253` | `router.go:1929` | `Post` | `/raster/mosaic` | `rt.procH.RasterMosaic` | Auth Required |
| `RTE-254` | `router.go:1933` | `Post` | `/raster/contours` | `rt.procH.RasterContours` | Auth Required |
| `RTE-255` | `router.go:1937` | `Post` | `/raster/hillshade` | `rt.procH.RasterHillshade` | Auth Required |
| `RTE-256` | `router.go:1945` | `Get` | `/terrain/engines` | `rt.terrainH.GetEngines` | Auth Required |
| `RTE-257` | `router.go:1949` | `Post` | `/terrain/inspect` | `rt.terrainH.InspectDEM` | Auth Required |
| `RTE-258` | `router.go:1953` | `Post` | `/terrain/inspect-layer` | `rt.terrainH.InspectLayer` | Auth Required |
| `RTE-259` | `router.go:1957` | `Post` | `/terrain/reconstruct` | `rt.terrainH.ReconstructSurface` | Auth Required |
| `RTE-260` | `router.go:1961` | `Post` | `/terrain/recommend` | `rt.terrainH.RecommendParams` | Auth Required |
| `RTE-261` | `router.go:1965` | `Post` | `/terrain/hillshade` | `rt.terrainH.RunHillshade` | Auth Required |
| `RTE-262` | `router.go:1969` | `Post` | `/terrain/contours` | `rt.terrainH.RunContours` | Auth Required |
| `RTE-263` | `router.go:1976` | `Get` | `/terrain/jobs/` | `rt.terrainH.DownloadOutput` | Auth Required |
| `RTE-264` | `router.go:1984` | `Post` | `/analysis/topology` | `rt.procH.TopologyValidation` | Auth Required |
| `RTE-265` | `router.go:1995` | `Get` | `/analysis/topology/` | `rt.procH.GetTopologyResults` | Auth Required |
| `RTE-266` | `router.go:2000` | `Get` | `/analysis/topology/` | `rt.procH.GetTopologyErrors` | Auth Required |
| `RTE-267` | `router.go:2005` | `Post` | `/analysis/topology/` | `rt.procH.FixTopologyErrors` | Auth Required |
| `RTE-268` | `router.go:2014` | `Get` | `/jobs` | `rt.procH.ListJobs` | Auth Required |
| `RTE-269` | `router.go:2021` | `Get` | `/jobs/` | `rt.procH.GetJob` | Auth Required |
| `RTE-270` | `router.go:2029` | `Post` | `/jobs/` | `rt.procH.CancelJob` | Auth Required |
| `RTE-271` | `router.go:2034` | `Get` | `/jobs/` | `rt.procH.GetJobResult` | Auth Required |
| `RTE-272` | `router.go:2039` | `Get` | `/jobs/` | `rt.procH.GetJobLogs` | Auth Required |
