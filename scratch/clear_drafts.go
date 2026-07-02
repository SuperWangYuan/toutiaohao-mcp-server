package main

import (
	"context"
	"fmt"

	"github.com/example/toutiaohao-mcp-server/browser"
	"github.com/example/toutiaohao-mcp-server/cookies"
	"github.com/example/toutiaohao-mcp-server/toutiaohao"
	"github.com/sirupsen/logrus"
)

func main() {
	logrus.SetLevel(logrus.DebugLevel)
	
	cookieStore := cookies.NewFileCookieStore("cookies.json")
	ctx := context.Background()

	// Get all drafts
	params := &toutiaohao.ArticleListParams{
		Status:   "draft", // Assuming "draft" or "all"
		PageSize: 10,
	}

	resp, err := toutiaohao.GetArticleList(ctx, params, cookieStore)
	if err != nil {
		fmt.Printf("Failed to get article list: %v\n", err)
		return
	}

	drafts := []toutiaohao.ArticleItem{}
	for _, item := range resp.Articles {
		statusStr := fmt.Sprintf("%v", item.Status)
		if statusStr == "1" || statusStr == "5" { // sometimes draft is 1 or 5
			drafts = append(drafts, item)
		}
	}
	
	if len(drafts) == 0 {
		fmt.Println("No drafts found!")
		return
	}
	
	fmt.Printf("Found %d drafts to delete.\n", len(drafts))

	b := browser.NewBrowser(false)
	defer b.Close()
	page := b.NewPage()
	defer page.Close()

	for _, draft := range drafts {
		fmt.Printf("Deleting draft: %s (%s)\n", draft.Title, draft.ID)
		err := toutiaohao.DeleteDraftByBrowserWithTitle(ctx, page, draft.ID, draft.Title)
		if err != nil {
			fmt.Printf("Error deleting draft %s: %v\n", draft.ID, err)
		} else {
			fmt.Printf("Successfully deleted draft %s\n", draft.ID)
		}
	}
}
