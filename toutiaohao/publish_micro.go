package toutiaohao

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/example/toutiaohao-mcp-server/configs"
	"github.com/example/toutiaohao-mcp-server/cookies"
	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
	log "github.com/sirupsen/logrus"
)

// ValidateMicroPost 校验微头条参数
func ValidateMicroPost(content string, images []string, topic string) error {
	if strings.TrimSpace(content) == "" {
		return fmt.Errorf("content is required")
	}
	if utf8.RuneCountInString(content) > configs.MaxWeitoutiaoLength {
		return fmt.Errorf("content exceeds %d characters limit", configs.MaxWeitoutiaoLength)
	}
	if len(images) > configs.MaxImagesPerPost {
		return fmt.Errorf("images count exceeds %d limit", configs.MaxImagesPerPost)
	}
	return nil
}

// MicroPostAction 微头条发布操作
type MicroPostAction struct {
	page        *rod.Page
	cookieStore cookies.Cookier
}

// NewMicroPostAction 创建微头条发布操作
func NewMicroPostAction(page *rod.Page, cookieStore cookies.Cookier) *MicroPostAction {
	return &MicroPostAction{page: page, cookieStore: cookieStore}
}

// Publish 发布微头条
func (a *MicroPostAction) Publish(ctx context.Context, content string, images []string, topic string, publishTime interface{}) error {
	if err := ValidateMicroPost(content, images, topic); err != nil {
		return err
	}

	// 拼接话题
	fullContent := content
	if topic != "" {
		if !strings.HasPrefix(topic, "#") {
			topic = "#" + topic + "#"
		}
		fullContent = topic + " " + content
	}

	// 导航到微头条发布页
	log.Info("Navigating to micro post publish page...")
	if err := a.page.Navigate(configs.PublishMicro); err != nil {
		return fmt.Errorf("failed to navigate: %w", err)
	}
	if err := a.page.WaitLoad(); err != nil {
		return fmt.Errorf("failed to wait load: %w", err)
	}
	time.Sleep(2 * time.Second)

	// 检查并处理登录状态 (包含扫码等待)
	if err := EnsureLogin(a.page, a.cookieStore); err != nil {
		return err
	}

	// 重新导航到微头条发布页以确保页面处于已登录下的正确渲染
	if err := a.page.Navigate(configs.PublishMicro); err != nil {
		return fmt.Errorf("failed to navigate: %w", err)
	}
	_ = a.page.Timeout(15 * time.Second).WaitLoad()
	time.Sleep(2 * time.Second)

	// 查找编辑器并输入内容
	if err := a.inputContent(fullContent); err != nil {
		return fmt.Errorf("failed to input content: %w", err)
	}

	// 上传图片
	if len(images) > 0 {
		if err := a.uploadImages(images); err != nil {
			return fmt.Errorf("图片上传失败: %w", err)
		}
	}

	// 今日头条微头条网页端不支持定时发布，此处仅打印警告并忽略
	if publishTime != nil {
		hasTime := false
		switch t := publishTime.(type) {
		case string:
			if t != "" {
				hasTime = true
			}
		case int, int64, float64:
			hasTime = true
		}
		if hasTime {
			log.Warn("今日头条微头条网页端不支持定时发布功能，定时发布参数已被忽略")
		}
	}

	// 点击发布按钮
	if err := a.clickPublish(); err != nil {
		return fmt.Errorf("failed to publish: %w", err)
	}

	log.Info("Micro post published successfully")
	return nil
}

// inputContent 在编辑器中输入内容
func (a *MicroPostAction) inputContent(content string) error {
	el, sel, err := findElement(a.page, 3*time.Second, MicroEditorSelectors)
	if err != nil {
		return fmt.Errorf("no editor element found: %w", err)
	}
	log.Infof("Found editor using selector: %s", sel)
	if err := inputTextWithFallback(el, content); err != nil {
		return fmt.Errorf("failed to set editor content: %w", err)
	}
	log.Info("Content input successful")
	return nil
}

// uploadImages 上传图片
func (a *MicroPostAction) uploadImages(images []string) error {
	for idx, img := range images {
		logMicroMemoryStats(fmt.Sprintf("准备上传微头条图片 %d/%d 前", idx+1, len(images)))
		localPath, cleanup, err := downloadImageToTemp(img)
		if err != nil {
			return fmt.Errorf("准备图片失败 (%s): %w", img, err)
		}
		if err := a.uploadSingleMicroImage(localPath, idx+1, len(images)); err != nil {
			cleanup()
			return err
		}
		cleanup()
		logMicroMemoryStats(fmt.Sprintf("完成上传微头条图片 %d/%d 后", idx+1, len(images)))
	}

	log.Info("微头条图片已全部成功插入")
	return nil
}

func (a *MicroPostAction) uploadSingleMicroImage(localPath string, index, total int) error {
	const chooserTimeout = 15 * time.Second
	setFiles, err := a.page.HandleFileDialog()
	if err != nil {
		return fmt.Errorf("初始化微头条 Chrome 文件选择器拦截失败: %w", err)
	}
	done := make(chan error, 1)
	go func() {
		done <- setFiles([]string{localPath})
	}()

	if err := a.clickMicroImageUploadButton(5 * time.Second); err != nil {
		_ = proto.PageSetInterceptFileChooserDialog{Enabled: false}.Call(a.page)
		return fmt.Errorf("点击微头条图片按钮失败: %w", err)
	}

	if completed, err := waitFileChooserDone(done, 2*time.Second); completed {
		if err != nil {
			return fmt.Errorf("Chrome 文件选择器写入微头条图片失败: %w", err)
		}
		log.Infof("Chrome 文件选择器已接收微头条图片 %d/%d: %s", index, total, localPath)
	} else {
		if err := a.clickMicroLocalUploadTrigger("mcp-micro-local-upload-trigger", 8*time.Second); err != nil {
			_ = proto.PageSetInterceptFileChooserDialog{Enabled: false}.Call(a.page)
			return fmt.Errorf("未找到微头条上传面板的本地上传按钮: %w", err)
		}
		select {
		case err := <-done:
			if err != nil {
				return fmt.Errorf("Chrome 文件选择器写入微头条图片失败: %w", err)
			}
			log.Infof("Chrome 文件选择器已接收微头条图片 %d/%d: %s", index, total, localPath)
		case <-time.After(chooserTimeout):
			_ = proto.PageSetInterceptFileChooserDialog{Enabled: false}.Call(a.page)
			return fmt.Errorf("等待微头条 Chrome 文件选择器弹出超时（%s）", chooserTimeout)
		}
	}

	if err := a.waitAndConfirmMicroImageUpload(index); err != nil {
		return err
	}
	return nil
}

func (a *MicroPostAction) clickMicroImageUploadButton(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var lastScan string
	for time.Now().Before(deadline) {
		res, _ := a.page.Eval(`() => {
			document.querySelectorAll('.mcp-micro-upload-button').forEach(el => el.classList.remove('mcp-micro-upload-button'));
			const visible = (el) => {
				if (!el) return false;
				const style = window.getComputedStyle(el);
				const rect = el.getBoundingClientRect();
				return style.display !== 'none' && style.visibility !== 'hidden' && rect.width > 0 && rect.height > 0;
			};
			const clean = (el) => (el.textContent || el.getAttribute('title') || el.getAttribute('aria-label') || '').replace(/\s+/g, '').trim();
			const candidates = Array.from(document.querySelectorAll('button, [role="button"], label, [title*="图片"], [aria-label*="图片"]')).filter(visible);
			const debug = candidates.map(el => ({tag: el.tagName, className: String(el.className || '').slice(0, 80), text: clean(el).slice(0, 30)})).slice(0, 12);
			let target = candidates.find(el => clean(el) === '图片' || clean(el) === '插入图片' || clean(el).includes('图片'));
			if (!target) {
				const span = Array.from(document.querySelectorAll('span')).filter(visible).find(el => clean(el).includes('图片'));
				if (span) target = span.closest('button, [role="button"], label') || span;
			}
			if (target) {
				target.scrollIntoView({ block: 'center', inline: 'center' });
				target.classList.add('mcp-micro-upload-button');
				return JSON.stringify({found:true, target:{tag:target.tagName, className:String(target.className || '').slice(0, 80), text:clean(target).slice(0, 40)}, debug});
			}
			return JSON.stringify({found:false, debug});
		}`)
		if res != nil {
			lastScan = res.Value.Str()
		}
		if err := physicalClickMarkedElement(a.page, ".mcp-micro-upload-button"); err == nil {
			log.Infof("微头条图片按钮点击成功，扫描结果: %s", lastScan)
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return fmt.Errorf("未找到微头条图片上传按钮，最后扫描结果: %s", lastScan)
}

func (a *MicroPostAction) clickMicroLocalUploadTrigger(markerClass string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var lastScan string
	for time.Now().Before(deadline) {
		res, _ := a.page.Eval(`(markerClass) => {
			document.querySelectorAll('.' + markerClass).forEach(el => el.classList.remove(markerClass));
			const visible = (el) => {
				if (!el) return false;
				const style = window.getComputedStyle(el);
				const rect = el.getBoundingClientRect();
				return style.display !== 'none' && style.visibility !== 'hidden' && rect.width > 0 && rect.height > 0;
			};
			const clean = (el) => (el.textContent || el.getAttribute('title') || el.getAttribute('aria-label') || '').replace(/\s+/g, '').trim();
			const roots = Array.from(document.querySelectorAll(
				'.upload-image-panel, .upload-handler-drag, .pgc-ic-image-tab-scope, .mp-ic-img-drawer, ' +
				'.byte-drawer, .semi-drawer, .byte-modal, .semi-modal, [role="dialog"], ' +
				'[class*="modal"], [class*="dialog"], [class*="drawer"]'
			)).filter(visible);
			const debug = [];
			for (const root of roots) {
				const controls = Array.from(root.querySelectorAll('button, [role="button"], label, .upload-handler, input[type="file"]'))
					.filter(el => visible(el) || el.matches('input[type="file"]'));
				debug.push({
					root: String(root.className || root.getAttribute('role') || root.tagName).slice(0, 80),
					text: clean(root).slice(0, 60),
					controls: controls.map(el => ({tag: el.tagName, className: String(el.className || '').slice(0, 60), text: clean(el).slice(0, 30)})).slice(0, 8)
				});
				let trigger = controls.find(el => el.matches('button, [role="button"], label') && clean(el) === '本地上传');
				if (!trigger) {
					trigger = controls.find(el => el.matches('button, [role="button"], label') && clean(el).startsWith('本地上传') && !clean(el).includes('扫码上传'));
				}
				if (!trigger) {
					const input = Array.from(root.querySelectorAll('input[type="file"]')).find(input => {
						const owner = input.closest('button, label, [role="button"]');
						return owner && clean(owner).startsWith('本地上传') && !clean(owner).includes('扫码上传');
					});
					if (input) trigger = input.closest('button, label, [role="button"]');
				}
				if (trigger) {
					trigger.scrollIntoView({ block: 'center', inline: 'center' });
					trigger.classList.add(markerClass);
					return JSON.stringify({found:true, trigger:{tag:trigger.tagName, className:String(trigger.className || '').slice(0, 80), text:clean(trigger).slice(0, 40)}, debug});
				}
			}
			return JSON.stringify({found:false, debug});
		}`, markerClass)
		if res != nil {
			lastScan = res.Value.Str()
		}
		if err := physicalClickMarkedElement(a.page, "."+markerClass); err == nil {
			log.Infof("微头条本地上传按钮点击成功，扫描结果: %s", lastScan)
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return fmt.Errorf("未找到微头条本地上传触发按钮，最后扫描结果: %s", lastScan)
}

func (a *MicroPostAction) waitAndConfirmMicroImageUpload(index int) error {
	log.Infof("等待微头条图片 %d 上传并生成缩略图...", index)
	imagesBefore := a.microEditorImageCount()
	deadline := time.Now().Add(45 * time.Second)
	confirmed := false
	confirmationAt := time.Time{}
	var lastState string
	for time.Now().Before(deadline) {
		result, errEval := a.page.Eval(`() => {
			document.querySelectorAll('.mcp-micro-image-confirm').forEach(el => el.classList.remove('mcp-micro-image-confirm'));
			const visible = (el) => {
				if (!el) return false;
				const style = window.getComputedStyle(el);
				const rect = el.getBoundingClientRect();
				return style.display !== 'none' && style.visibility !== 'hidden' && rect.width > 0 && rect.height > 0;
			};
			const clean = (el) => (el.textContent || el.getAttribute('title') || el.getAttribute('aria-label') || '').replace(/\s+/g, '').trim();
			const roots = Array.from(document.querySelectorAll(
				'.upload-image-panel, .upload-handler-drag, .pgc-ic-image-tab-scope, .mp-ic-img-drawer, ' +
				'.byte-drawer-wrapper, .byte-drawer, .semi-drawer, .byte-modal, .semi-modal, [role="dialog"]'
			)).filter(root => {
				if (!visible(root)) return false;
				const text = clean(root);
				return text.includes('上传图片') || text.includes('本地上传') || text.includes('我的素材') || text.includes('扫码上传');
			});
			if (!roots.length) {
				const text = (document.body && document.body.innerText || '').slice(-1200);
				return JSON.stringify({status:'closed', pageText:text});
			}
			for (const root of roots) {
				const busyText = clean(root);
				if (busyText.includes('上传中') || busyText.includes('处理中') || busyText.includes('正在上传')) {
					return JSON.stringify({status:'uploading', text:busyText.slice(0, 300)});
				}
				const errorText = busyText.match(/(?:无效图片数据|图片上传失败|上传失败|图片格式不支持|图片过大|网络异常)[^\n]*/);
				if (errorText) return JSON.stringify({status:'error', text:errorText[0]});
				const buttons = Array.from(root.querySelectorAll('button, [role="button"], a')).filter(visible);
				const btn = buttons.find(el => {
					const text = clean(el);
					return (text === '确定' || text === '确认' || text === '完成') && !el.disabled && el.getAttribute('aria-disabled') !== 'true';
				});
				if (btn) {
					btn.scrollIntoView({ block: 'center', inline: 'center' });
					btn.classList.add('mcp-micro-image-confirm');
					return JSON.stringify({status:'marked', text:clean(btn)});
				}
			}
			return JSON.stringify({status:'waiting', roots: roots.map(root => clean(root).slice(0, 300)).slice(0, 5)});
		}`)
		if errEval != nil {
			log.Warnf("在微头条图片弹窗中检测确定按钮时发生 JS 错误: %v", errEval)
			time.Sleep(500 * time.Millisecond)
			continue
		}
		status := ""
		stateText := ""
		if result != nil {
			var info struct {
				Status   string   `json:"status"`
				Text     string   `json:"text"`
				PageText string   `json:"pageText"`
				Roots    []string `json:"roots"`
			}
			_ = json.Unmarshal([]byte(result.Value.Str()), &info)
			status = info.Status
			stateText = info.Text
			if stateText == "" {
				stateText = strings.Join(info.Roots, " | ")
			}
			if stateText == "" {
				stateText = info.PageText
			}
			if status != "" {
				log.Infof("微头条图片上传弹窗状态: %s %s", status, truncateStr(stateText, 300))
			}
		}
		lastState = status + ": " + stateText
		switch status {
		case "closed":
			imagesAfter := a.microEditorImageCount()
			if imagesAfter > imagesBefore {
				log.Infof("微头条图片 %d 已插入编辑器，图片数 %d -> %d", index, imagesBefore, imagesAfter)
				return nil
			}
			if confirmed && time.Since(confirmationAt) >= 10*time.Second {
				return a.microImageUploadError(index, fmt.Sprintf("上传弹窗已关闭但编辑器图片数未增加（%d -> %d）", imagesBefore, imagesAfter))
			}
		case "marked":
			if !confirmed {
				if err := physicalClickMarkedElement(a.page, ".mcp-micro-image-confirm"); err != nil {
					return a.microImageUploadError(index, fmt.Sprintf("点击确定按钮失败: %v", err))
				}
				confirmed = true
				confirmationAt = time.Now()
				log.Infof("微头条图片 %d 上传确认按钮已点击，等待单次提交完成", index)
			}
			time.Sleep(500 * time.Millisecond)
		case "error":
			return a.microImageUploadError(index, stateText)
		default:
			time.Sleep(500 * time.Millisecond)
		}
	}

	if !confirmed {
		return a.microImageUploadError(index, "45 秒内未出现可点击的图片确认按钮；最后状态: "+lastState)
	}
	return a.microImageUploadError(index, "点击确定后 45 秒内未确认图片进入编辑器；最后状态: "+lastState)
}

func (a *MicroPostAction) microEditorImageCount() int {
	result, err := a.page.Eval(`() => {
		// 1. 尝试从文本 "共 X 张" 提取当前已上传图片总数
		const bodyText = (document.body && document.body.innerText) || '';
		const m = bodyText.match(/共\s*(\d+)\s*张/);
		if (m && m[1]) {
			return parseInt(m[1], 10);
		}

		// 2. 尝试从微头条图片缩略图列表/卡片中统计
		// 常见选择器：.image-list, .upload-image-list, [class*="upload-list"], [class*="image-item"]
		const thumbs = document.querySelectorAll(
			'.upload-list-item, .image-item, .pgc-image-item, [class*="image-preview"], ' +
			'[class*="upload-item"], [class*="thumb-item"], [class*="picture-item"]'
		);
		if (thumbs.length > 0) {
			return thumbs.length;
		}

		// 3. 兜底：如果是嵌入在编辑器内部的 img
		const editors = Array.from(document.querySelectorAll('.ProseMirror, [contenteditable="true"]'));
		const editor = editors.find(el => el.offsetWidth > 0 && el.offsetHeight > 0);
		if (editor) {
			const imgs = editor.querySelectorAll('img');
			if (imgs.length > 0) return imgs.length;
		}

		return 0;
	}`)
	if err != nil || result == nil {
		return 0
	}
	return result.Value.Int()
}

func (a *MicroPostAction) microImageUploadError(index int, reason string) error {
	const screenshot = "screenshot_micro_image_upload_error.png"
	safeScreenshot(a.page, screenshot)
	return fmt.Errorf("微头条图片 %d 上传未能验证成功: %s（诊断截图: %s）", index, reason, screenshot)
}

func logMicroMemoryStats(stage string) {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	log.Infof("[微头条图片内存] %s: alloc=%dMB sys=%dMB heap=%dMB", stage, mem.Alloc/1024/1024, mem.Sys/1024/1024, mem.HeapAlloc/1024/1024)
}

// clickPublish 点击发布按钮
func (a *MicroPostAction) clickPublish() error {
	if err := clickFirst(a.page, 3*time.Second, MicroPublishButtonSelectors, "publish button"); err != nil {
		return err
	}

	// 等待并检测发布结果
	if err := waitForPublishResult(a.page, 30*time.Second); err != nil {
		return err
	}

	// 检查确认弹窗
	confirmSelectors := []string{
		`//button[contains(text(), '确定')]`,
		`//button[contains(text(), '确认')]`,
	}
	if ce, _, err := findElement(a.page, 1*time.Second, confirmSelectors); err == nil && ce != nil {
		_ = ce.Click(proto.InputMouseButtonLeft, 1)
		time.Sleep(2 * time.Second)
	}

	return nil
}

// DraftSaveRequest 草稿保存请求
type DraftSaveRequest struct {
	DraftType int    `json:"draft_type"`
	DraftInfo string `json:"draft_info"`
	PostID    string `json:"post_id"`
}

// DraftInfo 草稿详情
type DraftInfo struct {
	Schema          string       `json:"schema"`
	Extra           DraftExtra   `json:"extra"`
	Content         string       `json:"content"`
	ContentRichSpan string       `json:"content_rich_span"`
	Images          []DraftImage `json:"images"`
	UpdateTime      int64        `json:"update_time"`
}

// DraftExtra 草稿扩展信息
type DraftExtra struct {
	ClaimExclusive         string `json:"claim_exclusive"`
	TuwenWttTransferSwitch string `json:"tuwen_wtt_transfer_switch"`
}

// DraftImage 草稿图片信息
type DraftImage struct {
	URL      string `json:"url"`
	WebURI   string `json:"web_uri"`
	URI      string `json:"uri"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	MimeType string `json:"mime_type"`
	FileSize int64  `json:"file_size"`
}

// BuildDraftRequest 构建草稿保存请求
func BuildDraftRequest(content string, images []DraftImage) *DraftSaveRequest {
	info := DraftInfo{
		Schema: "sslocal://send_thread",
		Extra: DraftExtra{
			ClaimExclusive:         "1",
			TuwenWttTransferSwitch: "1",
		},
		Content:         content,
		ContentRichSpan: `{"links":[]}`,
		Images:          images,
		UpdateTime:      time.Now().Unix(),
	}
	if info.Images == nil {
		info.Images = []DraftImage{}
	}

	infoJSON, _ := json.Marshal(info)
	return &DraftSaveRequest{
		DraftType: 1,
		DraftInfo: string(infoJSON),
		PostID:    "",
	}
}
