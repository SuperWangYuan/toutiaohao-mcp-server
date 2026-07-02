package main

import (
	"context"
	"fmt"
	"github.com/sirupsen/logrus"
	"github.com/example/toutiaohao-mcp-server/browser"
	"github.com/example/toutiaohao-mcp-server/cookies"
	"github.com/example/toutiaohao-mcp-server/toutiaohao"
)

func main() {
	logrus.SetLevel(logrus.DebugLevel)
	fmt.Println("Testing Markdown Table rendering in draft...")
	
	cookieStore := cookies.NewFileCookieStore("../cookies.json")
	
	b := browser.NewBrowser(false)
	defer b.Close()
	
	page := b.NewPage()
	defer page.Close()
	
	action := toutiaohao.NewArticlePublishAction(page, cookieStore)
	
	content := `这是一个测试文章。

测试 Markdown 表格：

| 姓名 | 年龄 | 职业 |
| --- | --- | --- |
| 张三 | 25 | 工程师 |
| 李四 | 30 | 设计师 |
| 王五 | 28 | 产品经理 |

以上是表格内容。`

	opts := &toutiaohao.ArticleOptions{
		SaveAsDraft: true,
	}

	res := action.Publish(context.Background(), "Markdown 表格渲染测试草稿", content, opts)
	if res != nil {
		fmt.Printf("Error: %v\n", res)
		return
	}
	
	fmt.Printf("Success! Draft created.\n")
}
