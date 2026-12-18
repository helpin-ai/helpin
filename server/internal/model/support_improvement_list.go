package model

// ImprovementFilter is shared by the three workspace queues. Page and item
// apply only to the selected queue, never to the counts of matching issues.
type ImprovementFilter struct {
	View, Item, Search, Sort string
	Categories, Work         []string
	Page                     int
}

// ImprovementPage includes counts after applying the viewer's access and filters.
type ImprovementPage struct {
	Items  []SupportCoverageGapListItem `json:"items"`
	Total  int64                        `json:"total"`
	Counts map[string]int64             `json:"counts"`
}
