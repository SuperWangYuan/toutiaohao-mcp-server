const mdToHtml = (md) => {
	let html = md;

	// ===== 在 HTML 实体编码之前，先提取并处理表格 =====
	const TABLE_PLACEHOLDER_PREFIX = '@@MARKDOWNTABLE-';
	const tables = [];
	let tableIdx = 0;

	// 匹配完整的 Markdown 表格块：表头 + 分隔行 + 数据行
	html = html.replace(/^(?:\|.+\|)\s*\n\|(?:[\s\-:]+\|)+\s*\n((?:\|.+\|\s*\n?)+)/gm, function(tableBlock) {
		const lines = tableBlock.trim().split('\n');
		if (lines.length < 3) return tableBlock; // 至少表头+分隔+1行数据

		const rows = [];
		lines.forEach(function(line, idx) {
			const trimmed = line.trim();
			const cells = trimmed.replace(/^\|/, '').replace(/\|$/, '').split('|');

			const isSeparator = cells.every(function(c) {
				return /^[\s\-:]+$/.test(c);
			});
			if (isSeparator) return;

			// 第1行是表头（th），其余是数据行（td）
			const tag = idx === 0 ? 'th' : 'td';
			const cellHtml = cells.map(function(c) {
				let cellText = c.trim().replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
				cellText = cellText.replace(/\*\*(.*?)\*\*/g, '<strong>$1</strong>');
				return '<' + tag + '>' + cellText + '</' + tag + '>';
			}).join('');
			rows.push('<tr>' + cellHtml + '</tr>');
		});

		if (rows.length < 2) return tableBlock;

		const tableHtml = '<table border="1" style="border-collapse: collapse; width: 100%;">' + rows.join('') + '</table>';
		tables.push(tableHtml);
		const ret = TABLE_PLACEHOLDER_PREFIX + tableIdx + '@@';
		tableIdx++;
		return ret;
	});

	// 进行 HTML 实体编码防注入，但需保留我们要解析出的 HTML
	html = html.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
	
	// 处理所有层级的标题 (### / #### 等) 并自动洗掉标题内的加粗 ** 符号
	html = html.replace(/^\s*(#{1,6})\s+(.*?)\s*#*\s*$/gm, (match, hashes, content) => {
		const level = hashes.length;
		let cleanContent = content.replace(/\*\*/g, '').replace(/__/g, '');
		return '<h' + level + '>' + cleanContent + '</h' + level + '>';
	});

	// 转换粗体 **text** 或 __text__ -> <strong>text</strong>
	html = html.replace(/\*\*(.*?)\*\*/g, '<strong>$1</strong>');
	html = html.replace(/__(.*?)__/g, '<strong>$1</strong>');

	// 转换斜体 *text* 或 _text_ -> <em>text</em>
	html = html.replace(/\*(.*?)\*/g, '<em>$1</em>');
	html = html.replace(/_(.*?)_/g, '<em>$1</em>');

	// 将无序列表项 - 或是 * 转换为 <li> 标签，保留内容
	html = html.replace(/^\s*[-*+]\s+(.*)$/gm, '<li>$1</li>');

	// 按行切分，对普通文字包裹 <p>，空行包裹 <p><br></p>，并拼装 <ul> 块
	let lines = html.split('\n');
	let inList = false;
	let formatted = [];
	
	for (let i = 0; i < lines.length; i++) {
		let line = lines[i].trim();
		if (line === '') {
			if (inList) {
				formatted.push('</ul>');
				inList = false;
			}
			formatted.push('<p><br></p>');
			continue;
		}
		
		// 判断标题
		if (line.startsWith('<h1') || line.startsWith('<h2') || line.startsWith('<h3') || line.startsWith('<h4') || line.startsWith('<h5') || line.startsWith('<h6')) {
			if (inList) {
				formatted.push('</ul>');
				inList = false;
			}
			formatted.push(line);
			continue;
		}
		
		// 判断表格占位符
		if (line.startsWith(TABLE_PLACEHOLDER_PREFIX)) {
			if (inList) {
				formatted.push('</ul>');
				inList = false;
			}
			formatted.push(line);
			continue;
		}
		
		// 判断列表项
		if (line.startsWith('<li>')) {
			if (!inList) {
				formatted.push('<ul>');
				inList = true;
			}
			formatted.push(line);
			continue;
		}
		
		// 列表项结束
		if (inList) {
			formatted.push('</ul>');
			inList = false;
		}
		
		formatted.push('<p>' + line + '</p>');
	}
	
	if (inList) {
		formatted.push('</ul>');
	}
	
	let finalHtml = formatted.join('');
	
	// ===== 在所有其他转换完成后，把表格占位符替换回真实 HTML =====
	finalHtml = finalHtml.replace(new RegExp(TABLE_PLACEHOLDER_PREFIX + '(\\d+)@@', 'g'), function(match, num) {
		return tables[parseInt(num, 10)] || match;
	});
	
	return finalHtml;
};

const content = `这是一个测试文章。

测试 Markdown 表格：

| 姓名 | 年龄 | 职业 |
| --- | --- | --- |
| 张三 | 25 | 工程师 |
| 李四 | 30 | 设计师 |
| 王五 | 28 | 产品经理 |

以上是表格内容。`;

console.log(mdToHtml(content));
