package models

const (
	OverlayWorkspaceMetadata     = "overlay_workspace"
	OverlayWorkspaceOnlyMetadata = "overlay_workspace_only"
)

func (l *MapLayer) IsOverlayWorkspaceLayer() bool {
	return l != nil && l.Metadata[OverlayWorkspaceMetadata] == true
}

func (l *MapLayer) IsOverlayWorkspaceOnly() bool {
	return l.IsOverlayWorkspaceLayer() && l.Metadata[OverlayWorkspaceOnlyMetadata] == true
}

func (d *Dataset) IsOverlaySource() bool {
	return d != nil && d.ExtractedMetadata[OverlayWorkspaceMetadata] == true
}
