package repoapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
)

func occupiedWikiPage() *apiError {
	return &apiError{http.StatusConflict, "that wiki path is already used or conflicts with a file, folder or letter case"}
}

func (s *Server) checkWikiPageVacancy(ctx context.Context, workspace, token, loreID, tip, page string) error {
	err := s.walkWikiTree(ctx, workspace, token, loreID, tip, func(node wikiTreeNode) error {
		if wikiPagePathConflict(node.loreDumpNode, page) {
			return occupiedWikiPage()
		}
		return nil
	})
	var api *apiError
	switch {
	case err == nil, errors.As(err, &api):
		return err
	case errors.Is(err, errWikiIndexFull):
		return &apiError{http.StatusConflict, "this wiki is too large to check the new path safely in the browser; use native Lore"}
	default:
		return &apiError{http.StatusBadGateway, "could not verify that the new wiki path is unused at the expected revision"}
	}
}

// A page cannot replace any existing node. Ancestors may be absent, or they
// must be real native folders whose spelling exactly matches the new path.
func wikiPagePathConflict(node loreDumpNode, page string) bool {
	name := strings.TrimSuffix(node.Name, "/")
	pageParts := strings.Split(page, "/")
	nodeParts := strings.Split(name, "/")
	for index := range min(len(pageParts), len(nodeParts)) {
		if !strings.EqualFold(pageParts[index], nodeParts[index]) {
			return false
		}
		if pageParts[index] != nodeParts[index] {
			return true
		}
	}
	if len(nodeParts) >= len(pageParts) {
		return true
	}
	return !strings.HasSuffix(node.Name, "/") || !strings.HasPrefix(node.TypeData, "child ") ||
		node.Flags&^uint32(0x4) != 0 || node.Mode > 0x1fff
}
