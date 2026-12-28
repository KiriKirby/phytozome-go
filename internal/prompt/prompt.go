// The contents of this file are subject to the Common Public Attribution License Version 1.0 (CPAL-1.0);
// you may not use this file except in compliance with the License. You may obtain a copy of the License at
// https://opensource.org/license/CPAL-1.0. Software distributed under the License is distributed on an "AS IS"
// basis, WITHOUT WARRANTY OF ANY KIND, either express or implied. The Original Code is phytozome GO. The
// Initial Developer is wangsychn. All portions of the code written by wangsychn are Copyright (c) 2026
// wangsychn. All Rights Reserved. Contributor(s): .

package prompt

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/gdamore/tcell/v2"

	"github.com/KiriKirby/phytozome-go/internal/model"
	"github.com/KiriKirby/phytozome-go/internal/motif"
	"github.com/KiriKirby/phytozome-go/internal/ncbi"
	"github.com/KiriKirby/phytozome-go/internal/notifyaudio"
	"github.com/KiriKirby/phytozome-go/internal/phylo"
	"github.com/KiriKirby/phytozome-go/internal/tui"
)

type Prompter struct {
	out                    io.Writer
	sessionPath            []string
	blastProgramPath       string
	homeNavigationEnabled  bool
	rowStates              map[string]tui.RowSelectionState
	blastRunStates         map[string]tui.BlastRunSelectionState
	keywordSelections      map[string][]bool
	blastSelections        map[string][]bool
	blastRunSelected       map[string][][]bool
	canvasTreeStates       map[string]tui.CanvasTreePanelState
	blastFilterSettings    model.BlastFilterSettings
	blastFilterFlags       map[string][]bool
	blastRunFilterFlags    map[string][][]bool
	lastExportSettings     ExportSettings
	lastExternalRefs       ExternalReferenceSettings
	externalRefsSet        bool
	loadKeywordFASTA       func(context.Context, model.KeywordResultRow) (string, error)
	loadBlastFASTA         func(context.Context, model.BlastResultRow) (string, error)
	detailLoadMu           sync.Mutex
	canvasTreePanelChanged func(state tui.CanvasTreePanelState, opened bool)
	canvasExternalUpdateMu sync.Mutex
	canvasExternalUpdate   func(selected [][]bool, msaFlags [][]bool)
	canvasExternalRefresh  func(refreshing bool, message string)
	canvasTreePreviewReady func() bool
	detailFASTACache       map[string]string
	keywordTableCuePending bool
	blastTableCuePending   bool
}

type FamilySearchProvider func(keyword string, scope []model.SpeciesCandidate) []model.SpeciesCandidate

var BlastFilterSuggest func(BlastFilterRequest) (BlastFilterSuggestion, error)

// The former BLAST filter remains in source for compatibility and archival
// purposes, but no UI or runtime path may execute it.
const legacyBlastFilterRuntimeEnabled = false

// PDF data-analysis reports are archived source only. Keep the implementation
// available for reference, but never expose or execute it at runtime.
const dataAnalysisPDFReportsEnabled = false

var invalidFileNameChars = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1F]`)
var numericValuePattern = regexp.MustCompile(`[-+]?\d*\.?\d+(?:[eE][-+]?\d+)?`)

const tableAliasDisplayLimit = 5

func columnHelp(en string, cn string, jp string) string {
	return "EN: " + strings.TrimSpace(en) + "\n中文：" + strings.TrimSpace(cn) + "\n日本語：" + strings.TrimSpace(jp)
}

func ColumnHelpEnglish(id string) string {
	help := ColumnHelpText(id)
	if strings.TrimSpace(help) == "" {
		return ""
	}
	const prefix = "EN:"
	if !strings.HasPrefix(help, prefix) {
		return strings.TrimSpace(help)
	}
	help = strings.TrimPrefix(help, prefix)
	if idx := strings.Index(help, "\n中文："); idx >= 0 {
		help = help[:idx]
	}
	return strings.TrimSpace(help)
}

func (p *Prompter) SetDetailLoaders(keyword func(row model.KeywordResultRow) (string, error), blast func(row model.BlastResultRow) (string, error)) {
	if keyword != nil {
		p.loadKeywordFASTA = func(_ context.Context, row model.KeywordResultRow) (string, error) { return keyword(row) }
	}
	if blast != nil {
		p.loadBlastFASTA = func(_ context.Context, row model.BlastResultRow) (string, error) { return blast(row) }
	}
}

func (p *Prompter) SetDetailContextLoaders(keyword func(context.Context, model.KeywordResultRow) (string, error), blast func(context.Context, model.BlastResultRow) (string, error)) {
	p.loadKeywordFASTA, p.loadBlastFASTA = keyword, blast
}

func (p *Prompter) SetCanvasTreePanelChanged(handler func(state tui.CanvasTreePanelState, opened bool)) {
	p.canvasTreePanelChanged = handler
}

func (p *Prompter) SetCanvasTreePreviewReady(handler func() bool) {
	p.canvasTreePreviewReady = handler
}

func (p *Prompter) UpdateOpenCanvasSelection(selected [][]bool, msaFlags [][]bool) {
	if p == nil {
		return
	}
	p.canvasExternalUpdateMu.Lock()
	update := p.canvasExternalUpdate
	p.canvasExternalUpdateMu.Unlock()
	if update != nil {
		update(cloneBoolMatrixPrompt(selected), cloneBoolMatrixPrompt(msaFlags))
	}
}

func (p *Prompter) UpdateOpenCanvasRefreshStatus(refreshing bool, message string) {
	if p == nil {
		return
	}
	p.canvasExternalUpdateMu.Lock()
	update := p.canvasExternalRefresh
	p.canvasExternalUpdateMu.Unlock()
	if update != nil {
		update(refreshing, strings.TrimSpace(message))
	}
}

func (p *Prompter) QueueKeywordResultTableCue() {
	if p == nil {
		return
	}
	p.keywordTableCuePending = true
}

func (p *Prompter) QueueBlastResultTableCue() {
	if p == nil {
		return
	}
	p.blastTableCuePending = true
}

func (p *Prompter) consumeKeywordResultTableCue() bool {
	if p == nil {
		return false
	}
	ready := p.keywordTableCuePending
	p.keywordTableCuePending = false
	return ready
}

func (p *Prompter) consumeBlastResultTableCue() bool {
	if p == nil {
		return false
	}
	ready := p.blastTableCuePending
	p.blastTableCuePending = false
	return ready
}

func promptTaskUpdate(update func(string)) func(string) {
	return func(message string) {
		if update != nil {
			update(message)
		}
	}
}

func prepareResultTableValue[T any](page tui.TaskPage, playCue bool, onStart func(), build func(update func(string)) (T, error)) (T, error) {
	if !playCue {
		return build(nil)
	}
	if onStart != nil {
		onStart()
	}
	value, err := tui.RunTaskValueContext(page, func(ctx context.Context, update func(string)) (T, error) {
		_ = ctx
		return build(promptTaskUpdate(update))
	})
	return value, err
}

func detailPageIsFASTA(pageIndex int, itemIndex int, totalPages int) bool {
	return itemIndex == 0 && pageIndex >= 0 && pageIndex == totalPages-1
}

var columnHelpText = map[string]string{
	"search_tern": columnHelp(
		"Original keyword, identifier, URL, or pasted term that produced this row. Use it to trace every result back to the exact input that generated it, especially when mixed protein IDs and report links are searched together.",
		"产生这一行结果的原始关键词、编号、URL 或粘贴内容。它用于把每个结果追踪回实际输入，尤其适合链接和 protein ID 混合搜索的时候。",
		"この行を生成した元のキーワード、ID、URL、または貼り付け入力です。リンクと protein ID を混ぜて検索した場合でも、各結果を実際の入力へ追跡できます。",
	),
	"label_name": columnHelp(
		"User-facing label assigned to this row. In keyword tables it labels the search item; in BLAST result tables it labels the hit itself, not the query that produced the hit.",
		"给这一行分配的用户可读标签。在 keyword 表格里它标记搜索项；在 BLAST 结果表格里它标记 hit 自己，不是产生这个 hit 的 query。",
		"この行に付けた表示用ラベルです。keyword table では検索項目を示し、BLAST result table では hit 自身を示します。hit を生んだ query ではありません。",
	),
	"labelname_type": columnHelp(
		"How label_name was obtained for this row, such as manual input, phgo_alias, source alias, auto_define parsing, BLAST-hit auto labeling, or identifier fallback.",
		"label_name 的获得方式，例如手动输入、phgo_alias、源 alias、auto_define，或编号回退。",
		"label_name の取得方法です。manual input、phgo_alias、source alias、auto_define、identifier fallback などを示します。",
	),
	"phgo_alias": columnHelp(
		"Authoritative alias list produced by the phytozome GO symbol name system. In keyword tables it belongs to the keyword result item; in BLAST tables it belongs to the BLAST hit row, while family BLAST grouping uses the stored query-source aliases instead.",
		"phytozome GO labelname 系统生成的权威别名列表。在 keyword 表格中它属于该 keyword 结果项；在 BLAST 表格中它属于 BLAST hit 结果项，而 family BLAST 分组使用的是已保存的查询来源项别名。",
		"phytozome GO の symbol name system が生成する authoritative alias list です。keyword table では keyword result item の別名、BLAST table では BLAST hit row の別名であり、Family BLAST grouping は保存済み query-source aliases を使います。",
	),
	"source_database": columnHelp(
		"Original database that produced this row, such as Phytozome or lemna. External references like UniProt and InterPro add columns later, but this field tells you where the primary hit came from.",
		"产生这一行结果的原始数据库，例如 Phytozome 或 lemna。UniProt 和 InterPro 等外部参考库只是后续加列；这个字段说明主要命中来自哪里。",
		"この行を生成した元データベースです。Phytozome や lemna などを示します。UniProt や InterPro は後から列を追加する外部参照であり、この列は主要ヒットの由来を示します。",
	),
	"blast_program": columnHelp(
		"BLAST program used for this search, for example BLASTP, BLASTN, BLASTX, or TBLASTN. The program determines whether nucleotide or protein sequence space was compared and how coordinates should be interpreted.",
		"本次搜索使用的 BLAST 程序，例如 BLASTP、BLASTN、BLASTX 或 TBLASTN。它决定比较的是核酸还是蛋白序列空间，也影响坐标和阅读框的解释方式。",
		"この検索に使われた BLAST プログラムです。BLASTP、BLASTN、BLASTX、TBLASTN などがあります。核酸空間かタンパク質空間か、座標やフレームをどう読むかに関わります。",
	),
	"hit_number": columnHelp(
		"Rank of the BLAST hit for the current query as reported by the BLAST parser. Lower ranks are usually stronger according to the BLAST output order, but biological relevance should still be checked with identity, coverage, annotation, and external references.",
		"当前 query 的 BLAST 命中排名。排名越靠前通常越强，但生物学相关性仍需要结合 identity、coverage、注释以及外部参考信息一起判断。",
		"現在の query に対する BLAST ヒット順位です。通常は上位ほど強いヒットですが、生物学的妥当性は identity、coverage、注釈、外部参照も合わせて判断します。",
	),
	"hsp_number": columnHelp(
		"HSP segment number within a BLAST hit. A single subject can contain multiple high-scoring segment pairs; this value identifies which aligned segment the row represents.",
		"同一个 BLAST 命中内部的 HSP 片段编号。一个 subject 可能有多个 high-scoring segment pair；这个值说明这一行代表哪一个比对片段。",
		"BLAST ヒット内の HSP セグメント番号です。1 つの subject に複数の high-scoring segment pair がある場合、この行がどのアラインメント片段かを示します。",
	),
	"protein": columnHelp(
		"Legacy BLAST hit target identifier column. It keeps the original geneid display mapping for compatibility with existing tables and exports; check subject_id, sequence_id, transcript_id, and defline when you need the exact source identifier type.",
		"历史 BLAST hit 目标编号列。为了兼容既有表格和导出，继续保持原来的 geneid 显示映射；需要确认源编号类型时，请结合 subject_id、sequence_id、transcript_id 和 defline 查看。",
		"従来の BLAST hit target identifier 列です。既存の table/export との互換性のため geneid 表示を維持します。正確な source identifier type は subject_id、sequence_id、transcript_id、defline と合わせて確認します。",
	),
	"blast_labelname": columnHelp(
		"Labelname of the query gene or sequence that produced this BLAST hit. This is separate from the hit row's own label_name.",
		"产生这个 BLAST hit 的查询 gene 或 sequence 的 labelname。它和 hit 自己的 label_name 分开。",
		"この BLAST hit を生んだ query gene/sequence の labelname です。hit 自身の label_name とは別です。",
	),
	"blast_geneid": columnHelp(
		"Transcript-style identifier of the query sequence that produced this BLAST hit. Internally this is the legacy BlastGeneID field, but it is shown as blast_transcript because keyword-to-BLAST and PHGO headers normally store the query transcript or transcript-like ID here.",
		"产生这个 BLAST hit 的查询序列的 transcript 风格编号。内部仍使用历史 BlastGeneID 字段，但外部显示为 blast_transcript，因为 keyword-to-BLAST 和 PHGO header 通常把 query transcript 或类似 transcript 的编号放在这里。",
		"この BLAST hit を生んだ query sequence の transcript 形式 ID です。内部では従来の BlastGeneID field を使いますが、keyword-to-BLAST と PHGO header では通常 query transcript または transcript-like ID が入るため、外部表示は blast_transcript です。",
	),
	"subject_id": columnHelp(
		"Subject identifier reported directly by BLAST. When it is empty or less readable, the program may display the protein identifier elsewhere, but this field preserves the BLAST-level subject name for debugging and traceability.",
		"BLAST 直接返回的 subject 编号。为空或不够可读时，程序可能在其他位置显示 protein 编号；但这个字段保留 BLAST 层面的 subject 名称，方便排查和追踪。",
		"BLAST が直接返した subject ID です。空または読みにくい場合は別の場所で protein ID を表示することがありますが、この列は BLAST レベルの subject 名を追跡用に保持します。",
	),
	"species": columnHelp(
		"Species or genome label for the target row. In cross-species work, this is the first field to check when comparing ortholog candidates, lineage-specific hits, or duplicated pathway genes.",
		"目标行所属的物种或基因组标签。做跨物种比较时，这是判断同源候选、谱系特异命中或通路基因复制情况时首先要看的字段。",
		"ターゲット行の種またはゲノムラベルです。種間比較では、オルソログ候補、系統特異的ヒット、経路遺伝子重複を確認する最初の項目です。",
	),
	"e_value": columnHelp(
		"BLAST expectation value. Smaller values indicate that the alignment is less likely to occur by chance in the searched database, but E-value should be interpreted together with coverage, target length, and conserved-domain evidence.",
		"BLAST 的期望值。数值越小表示该比对在数据库中随机出现的可能性越低，但需要结合 coverage、target length 和保守结构域证据一起解释。",
		"BLAST の期待値です。値が小さいほど、そのアラインメントが検索データベース内で偶然生じる可能性が低いことを示しますが、coverage、target length、保存ドメイン証拠と合わせて解釈します。",
	),
	"percent_identity": columnHelp(
		"Percentage of identical residues or bases inside the aligned region. It measures local similarity within the alignment span, not whole-protein identity, so a short high-identity match can still be biologically incomplete.",
		"比对区域内部完全相同的氨基酸或碱基百分比。它衡量的是比对跨度内的局部相似性，不等于全长蛋白 identity；短片段高 identity 仍可能是不完整命中。",
		"アラインメント領域内で一致したアミノ酸または塩基の割合です。全長タンパク質の identity ではなく局所的な類似度なので、短い高 identity ヒットでも不完全な場合があります。",
	),
	"align_query_length_percent": columnHelp(
		"Alignment length divided by query length, shown as a percentage. This is a quick query-coverage signal: high values mean most of the query participates in the hit, while low values often indicate a partial domain-only match.",
		"比对长度除以 query 长度后的百分比。这是快速判断 query coverage 的指标：高值说明 query 大部分参与比对，低值常提示只是局部结构域命中。",
		"アラインメント長を query 長で割った割合です。query coverage の簡易指標で、高い値は query の大部分がヒットしていること、低い値はドメインだけの部分ヒットである可能性を示します。",
	),
	"phgo_motif_matches": columnHelp(
		"One-based motif numbers whose complete patterns were found in the hit protein sequence by the optional PHgo motif checker. Blank means none matched or the checker was not used.",
		"可选 PHgo motif 检查器在命中蛋白序列中完整匹配到的 motif 序号（从 1 开始）。空白表示没有匹配，或本次未启用检查器。",
		"任意の PHgo motif checker がヒットタンパク質配列内で完全一致を確認した motif の1始まり番号です。空欄は一致なし、または未使用を示します。",
	),
	"interpro_entry_name": columnHelp(
		"InterPro entry names matched on the hit protein. These names summarize families, domains, repeats, sites, or superfamilies and help you see whether the hit carries annotations expected for the pathway protein being studied.",
		"命中蛋白匹配到的 InterPro 条目名称。这些名称概括家族、结构域、repeat、site 或超家族，可帮助判断 hit 是否带有研究通路蛋白应有的注释。",
		"hit タンパク質にマッチした InterPro エントリー名です。ファミリー、ドメイン、リピート、サイト、スーパーファミリーを要約し、研究対象の経路タンパク質に期待される注釈を持つか確認できます。",
	),
	"interpro_entry_type": columnHelp(
		"InterPro entry types matched on the hit, such as family, domain, homologous superfamily, repeat, or site. Type information helps separate broad family evidence from specific catalytic or binding-site evidence.",
		"命中蛋白匹配到的 InterPro 条目类型，例如 family、domain、homologous superfamily、repeat 或 site。类型信息能帮助区分宽泛的家族证据与更具体的催化位点或结合位点证据。",
		"hit にマッチした InterPro エントリータイプです。family、domain、homologous superfamily、repeat、site などがあります。広いファミリー証拠と特定の触媒/結合サイト証拠を区別できます。",
	),
	"interpro_coverage_percent": columnHelp(
		"Approximate percentage of the hit protein covered by InterPro match regions. Higher values suggest the hit has substantial annotated conserved content; lower values can indicate a small domain fragment or sparse annotation.",
		"命中蛋白被 InterPro 匹配区域覆盖的大致百分比。较高值说明 hit 有较多被注释的保守内容；较低值可能表示只有小结构域片段或注释较少。",
		"hit タンパク質が InterPro マッチ領域で覆われるおおよその割合です。高い値は保存注釈が多いこと、低い値は小さなドメイン断片または注釈が少ないことを示す場合があります。",
	),
	"interpro_match_regions": columnHelp(
		"InterPro and Pfam coordinate ranges on the hit protein. These regions show where conserved signatures sit on the sequence, which is useful for checking truncation, domain order, and whether a BLAST alignment overlaps the functional region.",
		"InterPro 和 Pfam 在命中蛋白上的坐标范围。这些区域说明保守 signature 位于序列的哪里，可用于检查截短、结构域顺序，以及 BLAST 比对是否覆盖功能区域。",
		"hit タンパク質上の InterPro/Pfam 座標範囲です。保存 signature が配列上のどこにあるかを示し、短縮、ドメイン順序、BLAST アラインメントが機能領域と重なるかの確認に役立ちます。",
	),
	"interpro_accessions": columnHelp(
		"All InterPro accessions matched on the hit protein. These IPR identifiers are stable handles for integrated entries and are useful for comparing annotations across species and database releases.",
		"命中蛋白匹配到的所有 InterPro accession。这些 IPR 编号是整合条目的稳定标识，适合用于跨物种和跨数据库版本比较注释。",
		"hit タンパク質にマッチした InterPro accession の一覧です。IPR ID は統合エントリーの安定した識別子であり、種間比較やデータベース更新間の注釈比較に役立ちます。",
	),
	"interpro_signature_accessions": columnHelp(
		"Underlying member-database signature accessions supporting the InterPro matches. They expose the raw evidence behind an integrated InterPro entry and can reveal which member database supplied the support.",
		"支持 InterPro 匹配的底层成员数据库 signature accession。它们展示整合 InterPro 条目背后的原始证据，也能看出是哪个成员数据库提供了支持。",
		"InterPro マッチを支える下位メンバーデータベース signature accession です。統合 InterPro エントリーの背後にある生の証拠と、どのメンバーデータベースが支えたかを示します。",
	),
	"interpro_pfam_accessions": columnHelp(
		"Pfam accessions reported through InterPro for this hit protein. Pfam IDs are often especially useful for conserved-domain checks because they represent curated protein family/domain models.",
		"InterPro 为该命中蛋白报告的 Pfam accession。Pfam ID 通常特别适合用于保守结构域检查，因为它们代表人工整理的蛋白家族/结构域模型。",
		"この hit タンパク質について InterPro から報告された Pfam accession です。Pfam ID は curated protein family/domain model を表すため、保存ドメイン確認に特に有用です。",
	),
	"target_length": columnHelp(
		"Target sequence length from the original database. Compare it with query length, alignment length, and UniProt canonical length to detect truncated proteins, unusually long isoforms, fragments, or annotation mismatches.",
		"原始数据库中的目标序列长度。可与 query length、alignment length 和 UniProt canonical length 对比，用来发现截短蛋白、异常长 isoform、片段或注释不匹配。",
		"元データベースのターゲット配列長です。query length、alignment length、UniProt canonical length と比較することで、短縮タンパク質、異常に長い isoform、断片、注釈不一致を検出できます。",
	),
	"target_uniprot_canonical_length_percent": columnHelp(
		"Original-database target_length divided by UniProt canonical protein length, shown as a percentage. Values near 100 suggest the source protein length is consistent with the UniProt canonical reference; much lower or higher values warn that the hit may be truncated, extended, or mapped to a different isoform.",
		"原始数据库的 target_length 除以 UniProt canonical protein length 后得到的百分比。接近 100 表示原始数据库蛋白长度与 UniProt 标准参考较一致；明显偏低或偏高提示 hit 可能截短、延长或映射到不同 isoform。",
		"元データベースの target_length を UniProt canonical protein length で割った割合です。100 に近い値は UniProt 標準参照と長さが一致することを示し、大きく低い/高い値は短縮、延長、別 isoform へのマッピングを示唆します。",
	),
	"align_len": columnHelp(
		"Length of the BLAST alignment. It is the span actually aligned between query and target, so it should be considered together with query length and target length rather than treated as a full-length match by itself.",
		"BLAST 比对区域的长度。它表示 query 与 target 实际参与比对的跨度，需要和 query length、target length 一起看，不能单独当作全长命中。",
		"BLAST アラインメントの長さです。query と target が実際に並んだ範囲なので、単独で全長ヒットとみなさず、query length と target length と合わせて見ます。",
	),
	"query_length": columnHelp(
		"Length of the query sequence used for BLAST. It is the denominator for query-coverage calculations and helps distinguish full-length protein searches from domain-only or fragment searches.",
		"用于 BLAST 的 query 序列长度。它是计算 query coverage 的分母，也能帮助区分全长蛋白搜索、结构域搜索或片段搜索。",
		"BLAST に使った query 配列の長さです。query coverage の分母であり、全長タンパク質検索、ドメインのみの検索、断片検索を区別する助けになります。",
	),
	"strands": columnHelp(
		"Query and target strand or translated frame direction reported by BLAST. This is especially important for nucleotide-based programs because orientation and frame affect how coordinates and gene models should be interpreted.",
		"BLAST 返回的 query 和 target 链方向或翻译阅读框方向。对核酸相关程序尤其重要，因为方向和 frame 会影响坐标和基因模型解释。",
		"BLAST が返す query と target の鎖方向または翻訳フレーム方向です。核酸系プログラムでは、向きと frame が座標や遺伝子モデルの解釈に影響するため特に重要です。",
	),
	"query_id": columnHelp(
		"Query sequence identifier reported by BLAST. In batch runs it helps connect a hit back to the exact FASTA entry, URL-derived sequence, or generated query record used in the search.",
		"BLAST 返回的 query 序列编号。在批量运行中，它帮助把 hit 追踪回具体 FASTA 条目、由 URL 得到的序列或程序生成的 query 记录。",
		"BLAST が返した query 配列 ID です。バッチ実行では、hit を特定の FASTA エントリー、URL 由来配列、生成された query レコードへ結び付けます。",
	),
	"query_from": columnHelp(
		"Start coordinate of the aligned region on the query sequence. Together with query_to, it shows which part of the query supports the hit and whether important termini or domains are missing.",
		"query 序列上比对区域的起始坐标。与 query_to 一起说明 query 的哪一段支持该 hit，以及是否缺失重要端部或结构域。",
		"query 配列上のアラインメント開始座標です。query_to と合わせて、query のどの部分が hit を支えているか、重要な末端やドメインが欠けていないかを示します。",
	),
	"query_to": columnHelp(
		"End coordinate of the aligned region on the query sequence. Use it with query_from and query_length to see whether the hit covers the catalytic region, a single domain, or nearly the full query.",
		"query 序列上比对区域的结束坐标。可与 query_from 和 query_length 一起判断 hit 覆盖的是催化区域、单个结构域还是接近全长 query。",
		"query 配列上のアラインメント終了座標です。query_from と query_length と合わせて、hit が触媒領域、単一ドメイン、ほぼ全長 query のどれを覆うか判断できます。",
	),
	"target_from": columnHelp(
		"Start coordinate of the aligned region on the target sequence. This helps locate the hit inside the target protein and compare BLAST alignment position with InterPro match regions.",
		"target 序列上比对区域的起始坐标。它帮助定位 hit 位于目标蛋白的哪一段，并可与 InterPro 匹配区域比较。",
		"target 配列上のアラインメント開始座標です。hit がターゲットタンパク質のどこに位置するかを示し、InterPro マッチ領域との比較に使えます。",
	),
	"target_to": columnHelp(
		"End coordinate of the aligned region on the target sequence. Use it with target_from and InterPro match regions to check whether the BLAST hit overlaps conserved or functional regions.",
		"target 序列上比对区域的结束坐标。可与 target_from 和 InterPro 匹配区域一起检查 BLAST 命中是否覆盖保守或功能区域。",
		"target 配列上のアラインメント終了座標です。target_from と InterPro マッチ領域と合わせて、BLAST hit が保存領域や機能領域と重なるか確認できます。",
	),
	"bitscore": columnHelp(
		"BLAST bit score. Higher values indicate stronger alignments independent of database size, making it useful for ranking hits within the same query and comparing HSP strength.",
		"BLAST bit score。数值越高表示比对越强，并且相对不受数据库大小影响，适合在同一 query 内排序 hit 和比较 HSP 强度。",
		"BLAST bit score です。値が高いほど強いアラインメントを示し、データベースサイズに依存しにくいため、同一 query 内の hit 順位や HSP 強度比較に役立ちます。",
	),
	"mismatches": columnHelp(
		"Number of mismatched positions in the alignment. It helps explain why percent identity is lower and can highlight divergent regions even when the total alignment length is long.",
		"比对中的不匹配位点数量。它能解释 percent identity 为什么降低，也能在总比对长度较长时提示哪些命中存在较多分化区域。",
		"アラインメント内の不一致位置数です。percent identity が低い理由を説明し、長いアラインメントでも分化した領域が多い hit を見つける助けになります。",
	),
	"gap_openings": columnHelp(
		"Number of gap-opening events in the alignment. Many gap openings can indicate insertions, deletions, assembly issues, annotation problems, or a hit that only partially preserves the expected protein architecture.",
		"比对中 gap opening 的数量。大量 gap opening 可能提示插入、缺失、组装问题、注释问题，或 hit 只部分保留预期蛋白结构。",
		"アラインメント中の gap opening 数です。多数の gap opening は挿入、欠失、アセンブリ問題、注釈問題、または期待されるタンパク質構造が部分的にしか保存されていないことを示す場合があります。",
	),
	"identical": columnHelp(
		"Count of identical positions in the alignment. This is the raw numerator behind percent identity and is useful when comparing alignments with very different lengths.",
		"比对中完全相同的位置数量。它是 percent identity 背后的原始分子，适合在比较长度差异很大的比对时参考。",
		"アラインメント中で完全一致した位置数です。percent identity の元になる実数で、長さが大きく異なるアラインメントを比較するときに有用です。",
	),
	"positives": columnHelp(
		"Count of positive-scoring positions in protein alignments. These include conservative amino-acid substitutions, so positives can reveal functional similarity even when exact identity is moderate.",
		"蛋白比对中正得分的位置数量。它包含保守氨基酸替换，因此即使 exact identity 中等，positives 也可能显示功能相似性。",
		"タンパク質アラインメントで正のスコアを持つ位置数です。保存的アミノ酸置換を含むため、identity が中程度でも機能的類似性を示すことがあります。",
	),
	"gaps": columnHelp(
		"Number of gap positions in the alignment. High gap counts can reduce confidence in a full-length ortholog call and should be checked together with InterPro regions and source annotations.",
		"比对中的 gap 位点数量。gap 数较高会降低全长同源判断的可信度，需要与 InterPro 区域和原始注释一起检查。",
		"アラインメント内の gap 位置数です。gap が多い場合は全長オルソログ判定の信頼性が下がるため、InterPro 領域や元注釈と一緒に確認します。",
	),
	"jbrowse_name": columnHelp(
		"Genome identifier used by Phytozome/JBrowse links. It is mostly a technical field, but it helps construct or debug genome-browser URLs for visual inspection of the hit locus.",
		"Phytozome/JBrowse 链接使用的基因组编号。它主要是技术字段，但可用于构建或排查 genome browser URL，以便查看命中位点。",
		"Phytozome/JBrowse リンクで使うゲノム ID です。主に技術的な項目ですが、hit locus を視覚的に確認するための genome browser URL 作成や確認に役立ちます。",
	),
	"target_id": columnHelp(
		"Internal target proteome or database identifier used by the source database. It is useful for troubleshooting API calls, sequence fetching, and cases where visible protein IDs are not enough to retrieve records.",
		"原始数据库使用的内部目标蛋白组或数据库编号。它适合用于排查 API 调用、序列获取，以及可见 protein ID 不足以取回记录的情况。",
		"元データベースが使う内部 target proteome または database ID です。API 呼び出し、配列取得、表示 protein ID だけではレコードを取得できない場合の確認に役立ちます。",
	),
	"sequence_id": columnHelp(
		"Internal sequence identifier used by the source database for peptide retrieval. It can differ from public protein IDs, so it is kept to make sequence-fetching and export behavior reproducible.",
		"原始数据库用于获取肽序列的内部 sequence identifier。它可能不同于公开 protein ID，因此保留它可以让序列获取和导出行为可重复。",
		"元データベースがペプチド取得に使う内部 sequence ID です。公開 protein ID と異なる場合があるため、配列取得と出力を再現できるよう保持します。",
	),
	"transcript_id": columnHelp(
		"Transcript identifier associated with the target hit. It helps connect protein-level BLAST hits to gene models, isoforms, transcript reports, and genome-browser evidence.",
		"目标命中关联的转录本编号。它帮助把蛋白层面的 BLAST hit 连接到基因模型、isoform、转录本报告和 genome browser 证据。",
		"target hit に関連する transcript ID です。タンパク質レベルの BLAST hit を遺伝子モデル、isoform、transcript report、genome browser 証拠につなぎます。",
	),
	"defline": columnHelp(
		"Original sequence definition line or annotation text from the source database. This field often contains functional hints, predicted protein descriptions, isoform notes, and source-specific naming that may not appear in external references.",
		"原始数据库中的序列 defline 或注释文本。这个字段常包含功能线索、预测蛋白描述、isoform 说明以及外部参考库里不一定出现的源数据库命名。",
		"元データベースの sequence definition line または注釈テキストです。機能の手がかり、予測タンパク質説明、isoform 情報、外部参照に出ないソース固有の名称を含むことがあります。",
	),
	"gene_report_url": columnHelp(
		"Source database report URL for the hit. Open it when you need to inspect aliases, gene models, transcript/protein pages, annotation context, or browser links directly in the original database.",
		"该命中在原始数据库中的报告页面 URL。需要直接查看 alias、基因模型、转录本/蛋白页面、注释上下文或浏览器链接时使用。",
		"hit の元データベースレポート URL です。alias、遺伝子モデル、transcript/protein ページ、注釈文脈、browser link を直接確認したいときに使います。",
	),
	"protein_id": columnHelp(
		"Protein-level identifier from the source database record. This should be populated only when the source record naturally provides a protein ID or protein accession.",
		"源数据库记录中的蛋白层面编号。只有当源记录自然提供 protein ID 或 protein accession 时才应该填入这里。",
		"source database record の protein-level identifier です。source record が protein ID または protein accession を自然に提供する場合だけここに入ります。",
	),
	"transcript": columnHelp(
		"Transcript or transcript-like identifier shown in keyword results. It helps distinguish isoforms and connect keyword hits to the source gene model.",
		"keyword 结果中显示的转录本或类似转录本编号。它帮助区分 isoform，并把 keyword 命中连接到原始基因模型。",
		"keyword 結果に表示される transcript または transcript 相当の ID です。isoform の区別や、keyword hit と元の遺伝子モデルの接続に役立ちます。",
	),
	"gene_identifier": columnHelp(
		"Gene-level identifier associated with the record. It is displayed as geneid and should not contain protein IDs or generic BLAST subject IDs.",
		"记录关联的基因层面编号。界面显示为 geneid，不应混入 protein ID 或通用 BLAST subject ID。",
		"レコードに関連する gene-level ID です。表示名は geneid で、protein ID や一般的な BLAST subject ID を混ぜないでください。",
	),
	"genome": columnHelp(
		"Genome assembly or dataset label from the source database. It tells you which release the record belongs to and is useful when comparing results across database versions.",
		"源数据库中的基因组组装或数据集标签。它说明记录属于哪个 release，在跨数据库版本比较结果时很有用。",
		"ソースデータベースの genome assembly または dataset label です。レコードがどの release に属するかを示し、データベースバージョン間の比較に役立ちます。",
	),
	"gnome": columnHelp(
		"Displayed genome/species label used by the current table. The spelling is kept for compatibility with existing table definitions, but the meaning is genome or species context.",
		"当前表格使用的 genome/species 显示标签。字段名保留了既有表格定义中的拼写，但含义是基因组或物种上下文。",
		"現在の表で使われる genome/species 表示ラベルです。既存の表定義との互換性のためこの綴りを保持していますが、意味はゲノムまたは種の文脈です。",
	),
	"location": columnHelp(
		"Genomic location for the source record when available. It helps check whether candidate genes cluster, overlap expected loci, or need visual inspection in a genome browser.",
		"源记录的基因组位置（如果可用）。它可用于检查候选基因是否成簇、是否落在预期位点，或是否需要在 genome browser 中查看。",
		"利用可能な場合のソースレコードのゲノム位置です。候補遺伝子のクラスター、期待 locus との一致、genome browser での確認が必要かを判断できます。",
	),
	"aliases": columnHelp(
		"Aliases reported by the source database. The first alias is often used as an automatic label name, and the full alias list helps recognize familiar gene symbols such as pathway enzyme names.",
		"源数据库报告的 alias。第一项 alias 常用于自动 label name，完整 alias 列表可帮助识别熟悉的基因符号，例如通路酶名称。",
		"ソースデータベースが報告する alias です。最初の alias は自動 label name に使われることが多く、全 alias 一覧は経路酵素名など既知の gene symbol の認識に役立ちます。",
	),
	"symbols": columnHelp(
		"Phytozome symbols reported directly by the source gene record. They are preserved as their own source field and are used for labelname only when synonyms are unavailable.",
		"Phytozome 基因记录直接报告的 symbols。它们作为独立源字段保留，只在 synonyms 不可用时才作为 labelname 的候选来源。",
		"Phytozome の gene record が直接報告する symbols です。独立した source field として保持し、synonyms がない場合だけ labelname 候補に使います。",
	),
	"synonyms": columnHelp(
		"Phytozome synonyms reported directly by the source gene record. They are the first Phytozome keyword alias source sent to labelname for each item.",
		"Phytozome 基因记录直接报告的 synonyms。它们是每个 Phytozome keyword 项目优先发送给 labelname 的 alias 来源。",
		"Phytozome の gene record が直接報告する synonyms です。各 Phytozome keyword 項目で最初に labelname へ渡す alias source です。",
	),
	"uniprot": columnHelp(
		"Source-database UniProt cross-reference when the original database already provides one. This is separate from the added UniProt external-reference columns and can help diagnose mapping agreement or disagreement.",
		"原始数据库自身提供的 UniProt 交叉引用。它不同于后续添加的 UniProt 外部参考列，可用于检查映射是否一致。",
		"元データベースがすでに提供している UniProt cross-reference です。追加された UniProt 外部参照列とは別で、マッピングの一致/不一致を確認できます。",
	),
	"discripition": columnHelp(
		"Description or annotation text from the source database. The field name keeps the existing table spelling, but the content is the source description used for quick functional interpretation.",
		"源数据库中的描述或注释文本。字段名保留既有表格拼写，但内容是用于快速功能判断的源数据库 description。",
		"ソースデータベースの description または注釈テキストです。フィールド名は既存表の綴りを保持していますが、内容は機能を素早く解釈するための説明です。",
	),
	"comments": columnHelp(
		"Additional source-database comments for the record. These may include notes that are not part of the main description but can still clarify annotation quality or special cases.",
		"该记录的源数据库附加 comments。这些内容可能不属于主要 description，但仍可说明注释质量或特殊情况。",
		"レコードに対するソースデータベースの追加 comments です。主要 description ではないものの、注釈品質や特殊ケースを理解する助けになる場合があります。",
	),
	"auto_define": columnHelp(
		"Automatic definition already reported by the selected source row, such as Phytozome auto_defline or lemna product/name text. For Phytozome keyword labelname it is only used as a fallback after synonyms and symbols are unavailable.",
		"所选源结果行已经报告的自动定义，例如 Phytozome auto_defline 或 lemna product/name 文本。对 Phytozome keyword 的 labelname 来说，它只在 synonyms 和 symbols 都不可用后作为回退来源。",
		"選択された source row がすでに持つ automatic definition です。Phytozome auto_defline や lemna product/name text などで、Phytozome keyword の labelname では synonyms と symbols がない場合の fallback としてのみ使います。",
	),
	"sequence_header_label": columnHelp(
		"Header label used when this row's sequence is exported or reused. It is designed to keep exported FASTA records identifiable in downstream BLAST, alignment, or phylogenetic tools.",
		"该行序列导出或复用时使用的 header label。它用于让导出的 FASTA 记录在后续 BLAST、比对或系统发育工具中保持可识别。",
		"この行の配列を出力または再利用するときの header label です。下流の BLAST、アラインメント、系統解析ツールで FASTA レコードを識別しやすくします。",
	),
	"uniprot_accession": columnHelp(
		"UniProtKB accession mapped to this hit by the external UniProt reference step. It identifies the specific UniProt entry used for standardized names, canonical length, GO, EC, domains, and other reference annotations.",
		"外部 UniProt 参考步骤映射到该 hit 的 UniProtKB accession。它标识用于标准名称、canonical length、GO、EC、结构域等参考注释的具体 UniProt 条目。",
		"外部 UniProt 参照ステップでこの hit にマップされた UniProtKB accession です。標準名、canonical length、GO、EC、ドメインなどの参照注釈に使った UniProt エントリーを示します。",
	),
	"uniprot_entry_name": columnHelp(
		"UniProt entry name, a compact UniProt identifier that often combines a protein mnemonic and organism code. It is useful for quickly recognizing reviewed model entries and comparing hits in exported tables.",
		"UniProt entry name，是通常由蛋白缩写和物种代码组成的紧凑 UniProt 标识。它适合快速识别 reviewed 模型条目，并在导出表格中比较 hit。",
		"UniProt entry name は、タンパク質 mnemonic と organism code を組み合わせた短い UniProt ID です。reviewed なモデルエントリーの認識や出力表での比較に役立ちます。",
	),
	"uniprot_reviewed": columnHelp(
		"UniProt review status. reviewed means a Swiss-Prot curated entry with stronger manual annotation support; unreviewed means a TrEMBL computationally annotated entry that can still be useful but should be interpreted more cautiously.",
		"UniProt 审核状态。reviewed 表示 Swiss-Prot 人工整理条目，注释支持通常更强；unreviewed 表示 TrEMBL 自动注释条目，仍有用但需要更谨慎解释。",
		"UniProt の review status です。reviewed は Swiss-Prot の手動 curated entry で注釈信頼度が高く、unreviewed は TrEMBL の計算注釈 entry で有用ですが慎重に解釈します。",
	),
	"uniprot_protein_name": columnHelp(
		"Recommended or submitted protein name reported by UniProt. This is often more standardized than source-database deflines and helps recognize enzyme families, transporters, transcription factors, and pathway proteins.",
		"UniProt 报告的推荐或提交蛋白名称。它通常比原始数据库 defline 更标准，有助于识别酶家族、转运蛋白、转录因子和通路蛋白。",
		"UniProt が報告する recommended または submitted protein name です。元データベースの defline より標準化されていることが多く、酵素ファミリー、輸送体、転写因子、経路タンパク質の認識に役立ちます。",
	),
	"uniprot_gene_names": columnHelp(
		"Gene names reported by UniProt, including primary and synonym names when available. They are useful for recognizing pathway enzyme symbols, family aliases, and alternative gene names without changing the source-database label.",
		"UniProt 报告的基因名称，包括可用的主名和同义名。它们有助于识别通路酶符号、家族别名和其他基因名，同时不会改变原始数据库的 label。",
		"UniProt が報告する gene name です。利用可能な primary name と synonym を含みます。経路酵素記号、ファミリー別名、別名遺伝子名の確認に役立ちますが、元データベースの label は変更しません。",
	),
	"uniprot_organism": columnHelp(
		"Organism name in the mapped UniProt entry. Compare it with the source species to detect cross-species mappings, close homolog mappings, or cases where UniProt has no exact species-specific entry.",
		"映射到的 UniProt 条目中的物种名称。可与原始 species 对比，用来发现跨物种映射、近缘同源映射，或 UniProt 没有精确物种条目的情况。",
		"マップされた UniProt エントリーの organism name です。source species と比較することで、種をまたぐマッピング、近縁 homolog へのマッピング、UniProt に厳密な種別エントリーがない場合を検出できます。",
	),
	"uniprot_organism_id": columnHelp(
		"NCBI taxonomy identifier from the UniProt entry. It provides a stable taxonomy handle for checking organism identity and for grouping results across species.",
		"UniProt 条目中的 NCBI taxonomy 编号。它提供稳定的分类学标识，可用于检查物种身份并跨物种分组结果。",
		"UniProt エントリーの NCBI taxonomy ID です。生物種の確認や種をまたぐ結果のグループ化に使える安定した分類 ID です。",
	),
	"uniprot_keywords": columnHelp(
		"Functional and biological keywords assigned by UniProt. They provide quick tags for processes, molecular functions, enzyme classes, locations, or annotation flags and are useful for manual review even when not shown in the compact table view.",
		"UniProt 分配的功能与生物学关键词。它们提供过程、分子功能、酶类型、定位或注释标记的快速标签，即使不在紧凑表格中显示，也适合详情和导出时人工检查。",
		"UniProt が付与した機能・生物学キーワードです。process、molecular function、enzyme class、location、annotation flag の素早いタグとして使え、コンパクト表に出ない場合でも詳細確認や出力で有用です。",
	),
	"uniprot_ec": columnHelp(
		"Enzyme Commission number from UniProt. EC numbers are especially important for metabolic pathway proteins because they connect hits to catalyzed reaction classes and pathway steps.",
		"UniProt 提供的 EC 酶编号。EC 对代谢通路蛋白尤其重要，因为它把 hit 连接到催化反应类别和通路步骤。",
		"UniProt の Enzyme Commission number です。EC 番号は代謝経路タンパク質で特に重要で、hit を触媒反応クラスや経路ステップへ結び付けます。",
	),
	"uniprot_go": columnHelp(
		"Gene Ontology terms from UniProt. These terms summarize molecular function, biological process, and cellular component evidence and can help compare predicted roles across species.",
		"UniProt 提供的 Gene Ontology 术语。它们概括分子功能、生物过程和细胞组分证据，可用于跨物种比较预测功能。",
		"UniProt の Gene Ontology term です。molecular function、biological process、cellular component の証拠を要約し、種間で予測役割を比較する助けになります。",
	),
	"uniprot_go_ids": columnHelp(
		"Stable GO identifiers from UniProt. IDs are safer than names for programmatic comparison because GO term names can be updated while identifiers remain stable.",
		"UniProt 提供的稳定 GO 编号。与名称相比，ID 更适合程序化比较，因为 GO term 名称可能更新，而编号更稳定。",
		"UniProt の安定した GO ID です。GO term 名は更新される可能性があるため、プログラムで比較する場合は ID の方が安全です。",
	),
	"uniprot_function": columnHelp(
		"UniProt function comment. For reviewed entries it may contain concise curated functional evidence; for unreviewed entries it can still provide useful predicted roles but should be checked against BLAST and InterPro evidence.",
		"UniProt 的 function 注释。reviewed 条目中可能包含简洁的人工整理功能证据；unreviewed 条目中也可能提供有用预测，但需要与 BLAST 和 InterPro 证据交叉检查。",
		"UniProt の function comment です。reviewed entry では curated な機能証拠を含む場合があり、unreviewed entry でも有用な予測を含みますが BLAST と InterPro 証拠と照合します。",
	),
	"uniprot_catalytic_activity": columnHelp(
		"UniProt catalytic activity comment, often including reactions, Rhea IDs, ChEBI compounds, and EC evidence. It is one of the most informative fields for pathway-enzyme interpretation.",
		"UniProt 的 catalytic activity 注释，通常包含反应、Rhea ID、ChEBI 化合物和 EC 证据。它是解释通路酶功能时最有信息量的字段之一。",
		"UniProt の catalytic activity comment です。reaction、Rhea ID、ChEBI compound、EC 証拠を含むことが多く、経路酵素の解釈で非常に有用な項目です。",
	),
	"uniprot_pathway": columnHelp(
		"Pathway comment from UniProt. It can directly mention metabolic or biological pathways and is useful for connecting a hit to pathway context before dedicated pathway databases are added.",
		"UniProt 的 pathway 注释。它可能直接提到代谢或生物学通路，在专门通路数据库接入前，可用于把 hit 连接到通路上下文。",
		"UniProt の pathway comment です。代謝経路や生物学的経路に直接触れる場合があり、専用 pathway database を追加する前でも hit を経路文脈へつなげられます。",
	),
	"uniprot_subcellular_location": columnHelp(
		"Subcellular location comment from UniProt. Localization can help evaluate functional plausibility, for example whether a candidate enzyme is predicted in the compartment expected for a pathway step.",
		"UniProt 的亚细胞定位注释。定位可帮助判断功能可信度，例如候选酶是否位于某个通路步骤预期的细胞区室。",
		"UniProt の subcellular location comment です。局在は機能的妥当性の評価に役立ち、候補酵素が経路ステップで期待される区画にあるか確認できます。",
	),
	"uniprot_protein_existence": columnHelp(
		"UniProt protein-existence evidence level. It indicates whether the protein is supported by protein-level evidence, transcript evidence, homology, prediction, or uncertainty.",
		"UniProt 的蛋白存在证据等级。它说明该蛋白是否有蛋白水平证据、转录本证据、同源证据、预测证据或不确定证据支持。",
		"UniProt の protein existence evidence level です。タンパク質レベル、転写産物、相同性、予測、不確実性のどの証拠に支えられるかを示します。",
	),
	"uniprot_annotation_score": columnHelp(
		"UniProt annotation score. Higher scores generally indicate richer annotation, but the score is not a direct measure of whether this BLAST hit is the correct functional ortholog.",
		"UniProt 注释评分。较高分通常表示注释更丰富，但该分数不能直接证明这个 BLAST hit 就是正确的功能同源基因。",
		"UniProt annotation score です。高いほど注釈が豊富な傾向がありますが、この BLAST hit が正しい機能的オルソログであることを直接示すものではありません。",
	),
	"uniprot_fragment": columnHelp(
		"Indicates whether UniProt marks the mapped sequence as a fragment. Fragment entries should be treated carefully when using canonical length, domain completeness, or pathway-enzyme interpretation.",
		"表示 UniProt 是否将映射序列标记为片段。使用 canonical length、结构域完整性或通路酶功能解释时，fragment 条目需要谨慎处理。",
		"マップされた配列が UniProt で fragment とされているかを示します。canonical length、ドメイン完全性、経路酵素解釈に使う場合は慎重に扱います。",
	),
	"uniprot_sequence_caution": columnHelp(
		"UniProt sequence caution notes. These warnings may mention frameshifts, conflicts, uncertain sequence regions, or other issues that affect confidence in length and domain interpretation.",
		"UniProt 的序列警告说明。这些 warning 可能提到 frameshift、冲突、不确定序列区域或其他会影响长度和结构域解释可信度的问题。",
		"UniProt の sequence caution notes です。frameshift、conflict、不確実な配列領域など、長さやドメイン解釈の信頼性に影響する問題を含む場合があります。",
	),
	"uniprot_pfam": columnHelp(
		"Pfam cross-references from UniProt. They provide an alternate route to conserved-domain evidence and can be compared with InterPro-derived Pfam accessions.",
		"UniProt 中的 Pfam 交叉引用。它们提供另一条保守结构域证据来源，可与 InterPro 派生的 Pfam accession 比较。",
		"UniProt の Pfam cross-reference です。保存ドメイン証拠への別ルートであり、InterPro 由来の Pfam accession と比較できます。",
	),
	"uniprot_interpro": columnHelp(
		"InterPro cross-references from UniProt. These are useful for comparing UniProt's cross-reference view with the direct InterPro API lookup performed by this program.",
		"UniProt 中的 InterPro 交叉引用。它们可用于比较 UniProt 交叉引用视图与本程序直接调用 InterPro API 得到的结果。",
		"UniProt の InterPro cross-reference です。このプログラムが直接 InterPro API で取得した結果と、UniProt 側の cross-reference view を比較できます。",
	),
	"uniprot_domain": columnHelp(
		"UniProt feature-table domain annotations. These are curated or predicted domain features on the UniProt sequence and can help interpret whether the BLAST hit preserves important functional architecture.",
		"UniProt feature table 中的 domain 注释。这些是 UniProt 序列上的人工整理或预测结构域特征，可帮助判断 BLAST hit 是否保留重要功能结构。",
		"UniProt feature table の domain annotation です。UniProt 配列上の curated または predicted domain feature で、BLAST hit が重要な機能構造を保持するか判断できます。",
	),
	"uniprot_region": columnHelp(
		"UniProt feature-table region annotations. Regions may describe functional segments, low-complexity regions, compositional bias, repeats, or other biologically meaningful spans.",
		"UniProt feature table 中的 region 注释。region 可能描述功能片段、低复杂度区域、组成偏倚、repeat 或其他有生物学意义的跨度。",
		"UniProt feature table の region annotation です。機能セグメント、低複雑性領域、組成バイアス、リピート、その他の生物学的に意味のある範囲を示す場合があります。",
	),
	"uniprot_motif": columnHelp(
		"UniProt motif feature annotations. Motifs can indicate short conserved functional patterns and should be checked when a pathway enzyme depends on a small catalytic or binding motif.",
		"UniProt motif 特征注释。motif 可提示短的保守功能模式；当通路酶依赖小的催化或结合 motif 时尤其值得检查。",
		"UniProt の motif feature annotation です。短い保存機能パターンを示すことがあり、経路酵素が小さな触媒/結合 motif に依存する場合は特に確認します。",
	),
	"uniprot_active_site": columnHelp(
		"UniProt active-site feature annotations. These are high-value functional residues; if a candidate lacks the expected active-site region, it may be a paralog, pseudogene, fragment, or unrelated hit.",
		"UniProt active site 特征注释。这些是价值很高的功能残基；如果候选缺少预期 active-site 区域，可能是旁系同源、假基因、片段或无关命中。",
		"UniProt の active-site feature annotation です。重要な機能残基を示します。候補が期待される active-site 領域を欠く場合、paralog、pseudogene、fragment、無関係な hit の可能性があります。",
	),
	"uniprot_binding_site": columnHelp(
		"UniProt binding-site feature annotations. These can identify residues or regions involved in ligand, metal, cofactor, DNA, or substrate binding, depending on the entry.",
		"UniProt binding site 特征注释。根据条目不同，它们可标识参与配体、金属、辅因子、DNA 或底物结合的残基或区域。",
		"UniProt の binding-site feature annotation です。entry によって、リガンド、金属、補因子、DNA、基質結合に関わる残基や領域を示します。",
	),
	"uniprot_alphafolddb": columnHelp(
		"AlphaFoldDB cross-reference from UniProt. It points to predicted structural models when available, useful for later structural inspection of conserved domains or active-site geometry.",
		"UniProt 中的 AlphaFoldDB 交叉引用。可指向可用的预测结构模型，适合后续查看保守结构域或 active-site 几何结构。",
		"UniProt の AlphaFoldDB cross-reference です。利用可能な予測構造モデルを指し、保存ドメインや active-site geometry の構造確認に役立ちます。",
	),
	"uniprot_pdb": columnHelp(
		"PDB structure cross-references from UniProt. Experimental structures, when present, provide strong support for domain architecture and functional residue interpretation.",
		"UniProt 中的 PDB 结构交叉引用。如果有实验结构，它们能为结构域构成和功能残基解释提供强支持。",
		"UniProt の PDB structure cross-reference です。実験構造がある場合、ドメイン構造や機能残基の解釈を強く支えます。",
	),
	"uniprot_canonical_length": columnHelp(
		"Canonical protein sequence length reported by UniProt. It is used as a standardized length reference for judging whether the original database target length is reasonable, truncated, extended, or likely mapped to a different isoform.",
		"UniProt 报告的 canonical 蛋白序列长度。它作为标准长度参考，用于判断原始数据库 target length 是否合理、截短、延长或可能映射到不同 isoform。",
		"UniProt が報告する canonical protein sequence length です。元データベースの target length が妥当か、短縮/延長か、別 isoform にマップされた可能性があるかを判断する標準長として使います。",
	),
}

func blastTableHeader(text string) string {
	return ColumnCompactHeader(text, ColumnDisplayOptions{Multiline: true})
}

func blastAlignQueryLengthPercent(row model.BlastResultRow) string {
	if row.AlignQueryLengthPercent != 0 {
		return fmt.Sprintf("%.2f", row.AlignQueryLengthPercent)
	}
	if row.QueryLength <= 0 {
		return ""
	}
	return fmt.Sprintf("%.2f", float64(row.AlignLength)/float64(row.QueryLength)*100)
}

var ErrBackToDatabaseSelection = errors.New("back to database selection")
var ErrBackToModeSelection = errors.New("back to mode selection")
var ErrBackToSpeciesSelection = errors.New("back to species selection")
var ErrBackToQueryInput = errors.New("back to query input")
var ErrBackToBlastProgram = errors.New("back to BLAST program selection")
var ErrBackToRowSelection = errors.New("back to row selection")
var ErrDialogClosed = errors.New("dialog closed")
var ErrAutoIdentifyRequested = errors.New("auto identify protein labels")
var ErrExitRequested = errors.New("exit requested")

type KeywordRowSelection struct {
	Rows            []model.KeywordResultRow
	Selected        []bool
	SelectedByGroup [][]bool
	GenerateFile    bool
	RunBlast        bool
	CreateCanvas    bool
}

type BlastRowSelection struct {
	Rows             []model.BlastResultRow
	GenerateFile     bool
	DoneAll          bool
	RunBlast         bool
	CreateCanvas     bool
	RunIndex         int
	Selected         []bool
	SelectedByRun    [][]bool
	RowsByRun        [][]model.BlastResultRow
	RowNumbers       []int
	RowNumbersByRun  [][]int
	FilterFlags      []bool
	FilterFlagsByRun [][]bool
	FilterSettings   model.BlastFilterSettings
	FilterApplied    bool
	FilterCleared    bool
}

type CanvasSelection struct {
	Items         []model.CanvasItem
	CurrentItem   int
	NextNumericID int
	GenerateFile  bool
	Action        string
	ActionRow     int
	SaveBaseName  string
	WriteSession  bool
	MSAFlagsByRun [][]bool
	TreeSettings  phylo.TreeSettings
	TreePanel     tui.CanvasTreePanelState
}

type BlastRunView struct {
	Item BlastQueryItemView
	Rows []model.BlastResultRow
}

type BlastRunSelectionOptions struct {
	OriginalRunCount int
}

type BlastQueryItemView struct {
	RawInput     string
	LabelName    string
	GeneID       string
	TranscriptID string
	ProteinID    string
	FamilyName   string
	MemberLabel  string
}

type ExportSettings struct {
	BaseName              string
	FolderName            string
	WriteReport           bool
	WriteSession          bool
	WriteText             bool
	WriteConvertedFasta   bool
	WriteAllRows          bool
	WriteExcel            bool
	WriteRawExcel         bool
	FastaHeaderMode       model.FastaHeaderMode
	UsePhgoHeader         bool
	PrependOnlyFirstQuery bool
}

type CanvasSaveSettings struct {
	BaseName            string
	WriteSession        bool
	WriteText           bool
	WriteConvertedFasta bool
	WriteAllRows        bool
	FastaHeaderMode     model.FastaHeaderMode
	UsePhgoHeader       bool
}

type BlastFilterSettingsResult struct {
	Settings    model.BlastFilterSettings
	ClearFilter bool
}

type ExternalReferenceSettings struct {
	AutoLabelBlastHits bool
	UseUniProt         bool
	UseInterPro        bool
	InterProSettings   model.InterProConservedRegionSettings
	MotifChecker       model.MotifCheckerSettings
}

type BlastFilterRequest struct {
	Rows          []model.BlastResultRow
	RowsByRun     [][]model.BlastResultRow
	Selected      []bool
	SelectedByRun [][]bool
	Settings      model.BlastFilterSettings
	CurrentRun    int
	Profile       string
}

type BlastFilterSuggestion struct {
	Selected      []bool
	Flags         []bool
	SelectedByRun [][]bool
	FlagsByRun    [][]bool
	Settings      model.BlastFilterSettings
}

type blastFilterClearResult struct {
	Selected      []bool
	Flags         []bool
	SelectedByRun [][]bool
	FlagsByRun    [][]bool
}

type blastFilterEvaluation struct {
	Reject         bool
	Score          int
	EValue         float64
	QueryCoverage  float64
	ReferenceScore int
}

type blastFilterPreparedRun struct {
	rows         []model.BlastResultRow
	selected     []bool
	flags        []bool
	evaluations  []blastFilterEvaluation
	rankingOrder []string
}

type tableColumnValue[T any] struct {
	ID        string
	Header    string
	Sortable  bool
	Reference string
	Help      string
	Value     func(T) string
}

func New(in io.Reader, out io.Writer) *Prompter {
	return &Prompter{
		out:                   out,
		homeNavigationEnabled: true,
		rowStates:             make(map[string]tui.RowSelectionState),
		blastRunStates:        make(map[string]tui.BlastRunSelectionState),
		keywordSelections:     make(map[string][]bool),
		blastSelections:       make(map[string][]bool),
		blastRunSelected:      make(map[string][][]bool),
		canvasTreeStates:      make(map[string]tui.CanvasTreePanelState),
		blastFilterSettings:   model.DefaultBlastFilterSettings(),
		blastFilterFlags:      make(map[string][]bool),
		blastRunFilterFlags:   make(map[string][][]bool),
		detailFASTACache:      make(map[string]string),
	}
}

func (p *Prompter) SetHomeNavigationEnabled(enabled bool) {
	p.homeNavigationEnabled = enabled
}

func (p *Prompter) allowHome(enabled bool) bool {
	return enabled && p.homeNavigationEnabled
}

func (p *Prompter) SetDatabaseContext(database string) {
	database = strings.TrimSpace(database)
	if database == "" {
		p.sessionPath = nil
		return
	}
	p.sessionPath = []string{database}
}

func (p *Prompter) PushSessionContext(parts ...string) func() {
	if len(parts) == 0 {
		return func() {}
	}
	previous := append([]string(nil), p.sessionPath...)
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			p.sessionPath = append(p.sessionPath, part)
		}
	}
	return func() {
		p.sessionPath = previous
	}
}

func (p *Prompter) SetBlastProgramContext(program string) {
	p.blastProgramPath = strings.TrimSpace(program)
}

func (p *Prompter) RestoreExportSettings(settings ExportSettings) {
	p.lastExportSettings = settings
}

func (p *Prompter) SnapshotExportSettings() ExportSettings {
	return p.lastExportSettings
}

func (p *Prompter) RestoreExternalReferenceSettings(settings ExternalReferenceSettings) {
	p.lastExternalRefs = settings
	p.externalRefsSet = true
}

func (p *Prompter) SnapshotExternalReferenceSettings() ExternalReferenceSettings {
	return p.lastExternalRefs
}

func (p *Prompter) t(text string) string {
	return text
}

func (p *Prompter) tf(text string, args ...any) string {
	return fmt.Sprintf(text, args...)
}

func tuiNavError(nav tui.NavAction, backTarget error) error {
	switch nav {
	case tui.NavNone:
		return nil
	case tui.NavBack:
		if backTarget != nil {
			return backTarget
		}
		return nil
	case tui.NavHome:
		return ErrBackToDatabaseSelection
	case tui.NavExit:
		return ErrExitRequested
	default:
		return nil
	}
}

func (p *Prompter) tuiPath(parts ...string) []string {
	path := make([]string, 0, len(parts)+1+len(p.sessionPath))
	path = append(path, "phytozome GO")
	path = append(path, p.sessionPath...)
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			path = append(path, part)
		}
	}
	return path
}

func (p *Prompter) blastTUIPath(parts ...string) []string {
	base := []string{"Startup", "Species", "BLAST program selection"}
	if strings.TrimSpace(p.blastProgramPath) != "" {
		base = append(base, p.blastProgramPath)
	}
	base = append(base, parts...)
	return p.tuiPath(base...)
}

func firstNonEmptyText(values ...string) string {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			return value
		}
	}
	return ""
}

func (p *Prompter) ChooseDatabase() (string, error) {
	result, err := tui.RunChoicePage(tui.ChoicePage{
		Path:        p.tuiPath("Startup", "Database"),
		Title:       p.t("Database selection:"),
		Description: p.t("Choose the data source for this session."),
		Choices: []tui.Choice{
			{Value: "phytozome", Label: "phytozome", Description: p.t("original Phytozome workflow")},
			{Value: "lemna", Label: "lemna", Description: p.t("lemna.org download-backed workflow")},
			{Value: "tair", Label: "TAIR", Description: p.t("Arabidopsis TAIR workflow")},
		},
		AllowBack:   false,
		AllowHome:   false,
		ConfirmText: tui.ButtonSelect,
	})
	if err != nil {
		return "", err
	}
	if navErr := tuiNavError(result.Nav, ErrBackToDatabaseSelection); navErr != nil {
		return "", navErr
	}
	if result.Value == "" {
		return "", ErrExitRequested
	}
	return result.Value, nil
}

func (p *Prompter) ChooseMode() (string, error) {
	result, err := tui.RunChoicePage(tui.ChoicePage{
		Path:        p.tuiPath("Startup", "Mode"),
		Title:       p.t("Mode selection:"),
		Description: p.t("Choose what kind of search to run."),
		Choices: []tui.Choice{
			{Value: "blast", Label: "blast", Description: p.t("sequence / FASTA / URL query against one species")},
			{Value: "keyword", Label: "keyword", Description: p.t("keyword gene search within one species")},
		},
		AllowBack:   true,
		AllowHome:   p.allowHome(true),
		ConfirmText: tui.ButtonSelect,
	})
	if err != nil {
		return "", err
	}
	if navErr := tuiNavError(result.Nav, ErrBackToDatabaseSelection); navErr != nil {
		return "", navErr
	}
	if result.Value == "" {
		return "", ErrExitRequested
	}
	return result.Value, nil
}

func (p *Prompter) NewickBrowserTarget(backTarget error) (string, error) {
	result, err := tui.RunMultiLinePage(tui.MultiLinePage{
		Path:           p.tuiPath("Startup", "Explore", "Tree viewer browser"),
		Title:          p.t("Tree viewer browser"),
		Description:    p.t("Enter one local .nwk/.pgv path, file:// link, or http(s) .nwk/.pgv URL. Press Enter to open it in a new browser page."),
		AllowEmpty:     false,
		RawInput:       true,
		ConfirmOnEnter: true,
		AllowBack:      true,
		AllowHome:      p.allowHome(true),
		ConfirmText:    tui.ButtonOpen,
		AllowOpenFile:  true,
		OpenFileTitle:  "Open tree or viewer snapshot",
		Hints: []string{
			p.t("Only one line is accepted here, and it must point to a .nwk or .pgv file."),
			p.t("Each submission opens a new independent viewer page. Leaving this screen stops the local tree viewer service."),
		},
	})
	if err != nil {
		return "", err
	}
	if navErr := tuiNavError(result.Nav, backTarget); navErr != nil {
		return "", navErr
	}
	return strings.TrimSpace(result.Text), nil
}

func (p *Prompter) ChooseBlastTargetDatabase() (string, error) {
	result, err := tui.RunChoicePage(tui.ChoicePage{
		Path:        p.tuiPath("Startup", "Species", "Keyword input", "Keyword results", "BLAST target database"),
		Title:       p.t("BLAST target database:"),
		Description: p.t("Choose the database to BLAST the selected keyword rows against."),
		Choices: []tui.Choice{
			{Value: "phytozome", Label: "phytozome", Description: p.t("original Phytozome workflow")},
			{Value: "lemna", Label: "lemna", Description: p.t("lemna.org download-backed workflow")},
			{Value: "tair", Label: "TAIR", Description: p.t("Arabidopsis TAIR workflow")},
		},
		AllowBack:   true,
		AllowHome:   p.allowHome(true),
		ConfirmText: tui.ButtonSelect,
	})
	if err != nil {
		return "", err
	}
	if navErr := tuiNavError(result.Nav, ErrBackToRowSelection); navErr != nil {
		return "", navErr
	}
	if result.Value == "" {
		return "", ErrExitRequested
	}
	return result.Value, nil
}

// ChooseBlastProgram prompts the user to pick one BLAST program from the
// provided list of program names. The prompt accepts either a program number
// (1-based) or the program name (case-insensitive). Returns the selected
// program string as given in the `programs` slice.
func (p *Prompter) ChooseBlastProgram(programs []string) (string, error) {
	choices := make([]tui.Choice, 0, len(programs))
	seen := map[string]struct{}{}
	for _, program := range programs {
		program = strings.TrimSpace(program)
		if program == "" {
			continue
		}
		key := strings.ToLower(program)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		choices = append(choices, tui.Choice{
			Value:       program,
			Label:       program,
			Description: p.t(blastProgramDescription(program)),
		})
	}
	result, err := tui.RunChoicePage(tui.ChoicePage{
		Path:        p.tuiPath("Startup", "Species", "BLAST program selection"),
		Title:       p.t("BLAST program selection:"),
		Description: p.t("Choose the BLAST program that matches your query and target database."),
		Choices:     choices,
		AllowBack:   true,
		AllowHome:   p.allowHome(true),
		ConfirmText: tui.ButtonSelect,
		Hints:       []string{p.t("Up/Down choose item | Number keys select item"), p.t("Enter confirms the highlighted option.")},
	})
	if err != nil {
		return "", err
	}
	if navErr := tuiNavError(result.Nav, ErrBackToSpeciesSelection); navErr != nil {
		return "", navErr
	}
	if result.Value == "" {
		return "", ErrExitRequested
	}
	return result.Value, nil

}

func (p *Prompter) ConfigureBlastParameters(initial model.BlastRequest, programs []string) (model.BlastRequest, error) {
	result, err := tui.RunBlastParametersModal(tui.BlastParametersPage{
		Path:        p.tuiPath("BLAST", "Parameters"),
		Title:       p.t("BLAST parameters"),
		Message:     p.t("Review the local BLAST+ program, sensitivity, result limit, and query filtering before the search starts."),
		Programs:    programs,
		Initial:     initial,
		AllowBack:   true,
		ConfirmText: tui.ButtonRunBLAST,
	})
	if err != nil {
		return model.BlastRequest{}, err
	}
	if navErr := tuiNavError(result.Nav, ErrBackToQueryInput); navErr != nil {
		return model.BlastRequest{}, navErr
	}
	return result.Request, nil
}

func blastProgramDescription(program string) string {
	switch strings.ToLower(strings.TrimSpace(program)) {
	case "blastn":
		return "nucleotide query -> nucleotide/genome database"
	case "blastx":
		return "nucleotide query -> translated protein -> protein database"
	case "tblastn":
		return "protein query -> translated nucleotide/genome database"
	case "blastp":
		return "protein query -> protein database"
	default:
		return "BLAST search program"
	}
}

// ChooseBlastExecution asks whether to run the BLAST job on the server or
// locally. Returns \"server\" or \"local\". Accepts numeric choice or name.
func (p *Prompter) ChooseBlastExecution() (string, error) {
	result, err := tui.RunChoicePage(tui.ChoicePage{
		Path:        p.tuiPath("Startup", "Species", "BLAST program selection", "BLAST execution target"),
		Title:       p.t("BLAST execution target:"),
		Description: p.t("Choose where this BLAST job should run."),
		Choices: []tui.Choice{
			{Value: "server", Label: "server", Description: p.t("try the remote lemna.org BLAST service first")},
			{Value: "local", Label: "local", Description: p.t("download FASTA files automatically and run BLAST on this computer")},
		},
		AllowBack:   true,
		AllowHome:   p.allowHome(true),
		ConfirmText: tui.ButtonSelect,
		Hints:       []string{p.t("Local mode does not require you to prepare the FASTA files yourself."), p.t("It does require NCBI BLAST+ on PATH, including makeblastdb.")},
	})
	if err != nil {
		return "", err
	}
	if navErr := tuiNavError(result.Nav, ErrBackToBlastProgram); navErr != nil {
		return "", navErr
	}
	if result.Value != "" {
		return result.Value, nil
	}
	return "", ErrExitRequested

}

func (p *Prompter) SpeciesKeyword() (string, error) {
	result, err := tui.RunTextInputPage(tui.TextInputPage{
		Path:        p.tuiPath("Startup", "Species search"),
		Title:       p.t("Species search"),
		Description: p.t("Enter a partial species keyword such as 'spiro', 'wheat', or 'arabidopsis'."),
		Label:       p.t("Keyword"),
		AllowEmpty:  true,
		AllowBack:   true,
		AllowHome:   p.allowHome(true),
		ConfirmText: tui.ButtonSearch,
		Hints:       []string{p.t("You can search by abbreviated name, full scientific name, or common name.")},
	})
	if err != nil {
		return "", err
	}
	if navErr := tuiNavError(result.Nav, ErrBackToModeSelection); navErr != nil {
		return "", navErr
	}
	return result.Text, nil

}

func (p *Prompter) SelectSpecies(candidates []model.SpeciesCandidate) (model.SpeciesCandidate, error) {
	choices := make([]tui.Choice, 0, len(candidates))
	for i, candidate := range candidates {
		choices = append(choices, tui.Choice{
			Value:       strconv.Itoa(i),
			Label:       candidate.DisplayLabel(),
			Description: strings.TrimSpace(candidate.JBrowseName + targetIDLabel(candidate.ProteomeID)),
		})
	}
	result, err := tui.RunChoicePage(tui.ChoicePage{
		Path:        p.tuiPath("Startup", "Species selection"),
		Title:       p.t("Species selection"),
		Description: p.t("Select one species from the loaded candidates."),
		Choices:     choices,
		AllowBack:   true,
		AllowHome:   p.allowHome(true),
		ConfirmText: tui.ButtonSelect,
		Hints:       []string{p.t("Up/Down choose item | Number keys select item")},
	})
	if err != nil {
		return model.SpeciesCandidate{}, err
	}
	if navErr := tuiNavError(result.Nav, ErrBackToModeSelection); navErr != nil {
		return model.SpeciesCandidate{}, navErr
	}
	index, err := strconv.Atoi(result.Value)
	if err != nil || index < 0 || index >= len(candidates) {
		return model.SpeciesCandidate{}, ErrExitRequested
	}
	return candidates[index], nil

}

func (p *Prompter) SelectTAIRVersion(candidates []model.SpeciesCandidate) (model.SpeciesCandidate, error) {
	choices := make([]tui.Choice, 0, len(candidates))
	for i, candidate := range candidates {
		descriptionParts := []string{strings.TrimSpace(candidate.JBrowseName)}
		if strings.TrimSpace(candidate.ReleaseDate) != "" {
			descriptionParts = append(descriptionParts, strings.TrimSpace(candidate.ReleaseDate))
		}
		choices = append(choices, tui.Choice{
			Value:       strconv.Itoa(i),
			Label:       candidate.DisplayLabel(),
			Description: strings.Join(descriptionParts, " | "),
		})
	}
	result, err := tui.RunChoicePage(tui.ChoicePage{
		Path:        p.tuiPath("Startup", "TAIR version selection"),
		Title:       p.t("TAIR version selection"),
		Description: p.t("Select one TAIR release version from the loaded candidates."),
		Choices:     choices,
		AllowBack:   true,
		AllowHome:   p.allowHome(true),
		ConfirmText: tui.ButtonSelect,
		Hints:       []string{p.t("Up/Down choose version | Number keys select version")},
	})
	if err != nil {
		return model.SpeciesCandidate{}, err
	}
	if navErr := tuiNavError(result.Nav, ErrBackToModeSelection); navErr != nil {
		return model.SpeciesCandidate{}, navErr
	}
	index, err := strconv.Atoi(result.Value)
	if err != nil || index < 0 || index >= len(candidates) {
		return model.SpeciesCandidate{}, ErrExitRequested
	}
	return candidates[index], nil
}

func (p *Prompter) KeywordLabelNames(termCount int, backTarget error) ([]string, error) {
	for {
		result, err := tui.RunMultiLinePage(tui.MultiLinePage{
			Path:          p.tuiPath("Startup", "Keyword", "Label names"),
			Title:         p.t("Label names:"),
			Description:   fmt.Sprintf("Enter exactly %d label names, one per line. Use ~ for a blank label, or leave this page empty to skip labels.", termCount),
			AllowEmpty:    true,
			SkipWhenEmpty: true,
			AllowBack:     true,
			AllowHome:     p.allowHome(true),
			ConfirmText:   tui.ButtonApply,
			EmptyText:     tui.ButtonAuto,
			EmptyAction:   "auto",
			SkipText:      tui.ButtonSkip,
			SkipShortcut:  tui.ShortcutRetry,
			Hints:         []string{p.t("The label names stay aligned with the search terms in order.")},
		})
		if err != nil {
			return nil, err
		}
		if navErr := tuiNavError(result.Nav, backTarget); navErr != nil {
			return nil, navErr
		}
		if result.Action == "auto" {
			return nil, ErrAutoIdentifyRequested
		}
		if result.Action == "skip" || strings.TrimSpace(result.Text) == "" {
			return nil, nil
		}
		values := parseKeywordIdentityValues(strings.Split(result.Text, "\n"))
		if len(values) == termCount {
			return values, nil
		}
		if _, err := p.recoveryErrorAction(
			p.tuiPath("Startup", "Keyword", "Label names", "Validation"),
			p.t("Label names:"),
			fmt.Sprintf("Need exactly %d label names, got %d. Please re-enter.", termCount, len(values)),
			false,
			backTarget,
		); err != nil {
			return nil, err
		}
	}

}

func (p *Prompter) KeywordGeneLoci(termCount int, backTarget error) ([]string, error) {
	for {
		result, err := tui.RunMultiLinePage(tui.MultiLinePage{
			Path:          p.tuiPath("Startup", "Keyword", "Gene locus"),
			Title:         p.t("Gene locus:"),
			Description:   fmt.Sprintf("Enter exactly %d Gene locus values, one per line. Use ~ for a blank value, or leave this page empty to auto-generate from NCBI and the secondary database.", termCount),
			AllowEmpty:    true,
			SkipWhenEmpty: true,
			AllowBack:     true,
			AllowHome:     p.allowHome(true),
			ConfirmText:   tui.ButtonApply,
			EmptyText:     tui.ButtonAuto,
			EmptyAction:   "auto",
			SkipText:      tui.ButtonSkip,
			SkipShortcut:  tui.ShortcutRetry,
			Hints:         []string{p.t("The Gene locus values stay aligned with the protein search terms in order.")},
		})
		if err != nil {
			return nil, err
		}
		if navErr := tuiNavError(result.Nav, backTarget); navErr != nil {
			return nil, navErr
		}
		if result.Action == "auto" {
			return nil, ErrAutoIdentifyRequested
		}
		if result.Action == "skip" || strings.TrimSpace(result.Text) == "" {
			return nil, nil
		}
		values := parseKeywordIdentityValues(strings.Split(result.Text, "\n"))
		if len(values) == termCount {
			return values, nil
		}
		if _, err := p.recoveryErrorAction(
			p.tuiPath("Startup", "Keyword", "Gene locus", "Validation"),
			p.t("Gene locus:"),
			fmt.Sprintf("Need exactly %d Gene locus values, got %d. Please re-enter.", termCount, len(values)),
			false,
			backTarget,
		); err != nil {
			return nil, err
		}
	}
}

func (p *Prompter) BlastLabelNames(itemCount int, required bool, backTarget error) ([]string, error) {
	for {
		description := fmt.Sprintf("Enter exactly %d label names, one per line. Use ~ for a blank label.", itemCount)
		if itemCount == 1 && !required {
			description = p.t("Enter one label for this BLAST query, or leave this page empty to skip.")
		}
		result, err := tui.RunMultiLinePage(tui.MultiLinePage{
			Path:          p.blastTUIPath("BLAST input", "Label names"),
			Title:         p.t("Label names:"),
			Description:   description,
			AllowEmpty:    true,
			SkipWhenEmpty: true,
			AllowBack:     true,
			AllowHome:     p.allowHome(true),
			ConfirmText:   tui.ButtonApply,
			EmptyText:     tui.ButtonAuto,
			EmptyAction:   "auto",
			SkipText:      tui.ButtonSkip,
			SkipShortcut:  tui.ShortcutRetry,
			Hints:         []string{p.t("The labels stay aligned with the BLAST queries in order.")},
		})
		if err != nil {
			return nil, err
		}
		if navErr := tuiNavError(result.Nav, backTarget); navErr != nil {
			return nil, navErr
		}
		if result.Action == "auto" {
			return nil, ErrAutoIdentifyRequested
		}
		if (result.Action == "skip" || strings.TrimSpace(result.Text) == "") && !required {
			return make([]string, itemCount), nil
		}
		values := parseBlastIdentityValues(strings.Split(result.Text, "\n"))
		if len(values) == itemCount {
			return values, nil
		}
		if _, err := p.recoveryErrorAction(
			p.blastTUIPath("BLAST input", "Label names", "Validation"),
			p.t("Label names:"),
			fmt.Sprintf("Need exactly %d label names, got %d. Please re-enter.", itemCount, len(values)),
			false,
			backTarget,
		); err != nil {
			return nil, err
		}
	}

}

func (p *Prompter) OutputFolderName(backTarget error) (string, error) {
	result, err := tui.RunTextInputPage(tui.TextInputPage{
		Path:          p.blastTUIPath("BLAST input", "Output folder"),
		Title:         p.t("Output folder"),
		Description:   p.t("A folder name keeps all generated files together. Leave it blank to write files next to the program."),
		Label:         p.t("Folder"),
		AllowEmpty:    true,
		SkipWhenEmpty: true,
		AllowBack:     true,
		AllowHome:     p.allowHome(true),
		ConfirmText:   tui.ButtonApply,
	})
	if err != nil {
		return "", err
	}
	if navErr := tuiNavError(result.Nav, backTarget); navErr != nil {
		return "", navErr
	}
	return strings.TrimSpace(result.Text), nil

}

func (p *Prompter) DetailedReportAction(backTarget error) (string, error) {
	if !dataAnalysisPDFReportsEnabled {
		return "no", nil
	}
	result, err := tui.RunActionModalPage(tui.ActionModalPage{
		Path:    p.tuiPath("Startup", "Export", "Data analysis report"),
		Title:   p.t("Data analysis report (PDF)?"),
		Message: p.t("Choose whether to generate one PDF report for this export action."),
		Actions: []tui.Action{
			{Value: "close", Label: tui.ButtonClose},
			{Value: "no", Label: tui.ButtonNo},
		},
		ConfirmText:  tui.ButtonYes,
		ConfirmValue: "yes",
	})
	if err != nil {
		return "", err
	}
	if navErr := tuiNavError(result.Nav, backTarget); navErr != nil {
		return "", navErr
	}
	if result.Value == "close" {
		return "no", nil
	}
	if result.Value == "" {
		return "no", nil
	}
	return result.Value, nil

}

func (p *Prompter) ExternalReferenceSettings(backTarget error) (ExternalReferenceSettings, error) {
	defaultInterPro := model.DefaultInterProConservedRegionSettings()
	initial := ExternalReferenceSettings{
		AutoLabelBlastHits: false,
		UseUniProt:         false,
		UseInterPro:        false,
		MotifChecker:       model.MotifCheckerSettings{},
		InterProSettings:   defaultInterPro,
	}
	if p.externalRefsSet {
		initial = p.lastExternalRefs
	}
	result, err := tui.RunExternalReferenceModal(tui.ExternalReferencePage{
		Path:             p.blastTUIPath("BLAST input", "External references"),
		Title:            p.t("External references"),
		Message:          p.t("Choose which external evidence columns to add to the BLAST result table. These references enrich the table; they do not remove rows."),
		AutoLabelLabel:   p.t("Auto identify BLAST hit labelnames"),
		AutoLabelInitial: initial.AutoLabelBlastHits,
		UniProtLabel:     p.t("Add UniProt annotation columns"),
		UniProtInitial:   initial.UseUniProt,
		InterProLabel:    p.t("Add InterPro domain-evidence columns"),
		InterProInitial:  initial.UseInterPro,
		InterProSettings: tui.InterProConservedRegionSettings{
			CompareWithQuery:       initial.InterProSettings.CompareWithQuery,
			UsePfamAccession:       initial.InterProSettings.UsePfamAccession,
			UseInterProAccession:   initial.InterProSettings.UseInterProAccession,
			UseSignatureAccession:  initial.InterProSettings.UseSignatureAccession,
			UseEntryType:           initial.InterProSettings.UseEntryType,
			UseEntryName:           initial.InterProSettings.UseEntryName,
			UseCoverage:            initial.InterProSettings.UseCoverage,
			UseMatchRegions:        initial.InterProSettings.UseMatchRegions,
			PresentMinCoverage:     fmt.Sprintf("%.0f", initial.InterProSettings.PresentMinCoverage),
			PartialMinCoverage:     fmt.Sprintf("%.0f", initial.InterProSettings.PartialMinCoverage),
			PresentMinMatchedItems: strconv.Itoa(initial.InterProSettings.PresentMinMatchedItems),
			PartialMinMatchedItems: strconv.Itoa(initial.InterProSettings.PartialMinMatchedItems),
		},
		MotifCheckerInitial:  initial.MotifChecker.Enabled,
		MotifPatternsInitial: initial.MotifChecker.Motifs,
		AllowBack:            true,
		AllowHome:            p.allowHome(true),
		ConfirmText:          tui.ButtonApply,
	})
	if err != nil {
		return ExternalReferenceSettings{}, err
	}
	if navErr := tuiNavError(result.Nav, backTarget); navErr != nil {
		return ExternalReferenceSettings{}, navErr
	}
	settings := ExternalReferenceSettings{
		AutoLabelBlastHits: result.AutoLabelBlastHits,
		UseUniProt:         result.UseUniProt,
		UseInterPro:        result.UseInterPro,
		InterProSettings:   parseInterProSettings(result.InterProSettings),
		MotifChecker:       result.MotifChecker,
	}
	p.lastExternalRefs = settings
	p.externalRefsSet = true
	return settings, nil
}

func (p *Prompter) FamilyBlastSettings(preview FamilyBlastPreview, references model.FamilyBlastSettings, backTarget error) (FamilyBlastSettingsResult, error) {
	defaults := model.DefaultFamilyBlastSettings()
	if references.MinimumGroupSize < 2 {
		references.MinimumGroupSize = defaults.MinimumGroupSize
	}
	if strings.TrimSpace(references.RankingTieBreakerOrder) == "" {
		references.RankingTieBreakerOrder = defaults.RankingTieBreakerOrder
	}
	tuiSettings := tuiFamilyBlastSettingsFromModel(references)
	for {
		result, err := tui.RunFamilyBlastModal(tui.FamilyBlastPage{
			Path:                    p.blastTUIPath("BLAST input", "Family BLAST"),
			Title:                   p.t("Family BLAST"),
			Message:                 p.t("Some query names look like members of the same gene family. Keep each BLAST search separate, then review and export related members together."),
			Reference:               familyBlastReferenceMessage(references.UseUniProtReference, references.UseInterProReference),
			Groups:                  tuiFamilyBlastGroups(preview.Groups),
			PreviewUngrouped:        append([]string(nil), preview.Ungrouped...),
			PreviewUngroupedMembers: tuiFamilyBlastMembers(preview.UngroupedMembers),
			Settings:                tuiSettings,
			AllowBack:               true,
			AllowHome:               p.allowHome(true),
			ConfirmText:             tui.ButtonApply,
		})
		if err != nil {
			return FamilyBlastSettingsResult{}, err
		}
		if result.Nav == tui.NavRefresh {
			out := modelFamilyBlastSettingsFromTUI(result.Settings, references)
			return FamilyBlastSettingsResult{Settings: out, Refresh: true}, nil
		}
		if result.Nav == tui.NavCustomizeGroups {
			settings := result.Settings
			out := modelFamilyBlastSettingsFromTUI(settings, references)
			out.CustomizeGroups = true
			customResult, err := tui.RunFamilyBlastCustomizeModal(tui.FamilyBlastCustomizePage{
				Path:             p.blastTUIPath("BLAST input", "Family BLAST", "Customize groups"),
				Title:            p.t("Customize Family BLAST groups"),
				Message:          p.t("Review the proposed family groups. Move a member out from the left pane, or add an ungrouped query from the right pane. New groups can be created when the automatic grouping is not right."),
				Groups:           tuiFamilyBlastCustomGroups(preview.Groups),
				Ungrouped:        append([]string(nil), preview.Ungrouped...),
				UngroupedMembers: tuiFamilyBlastMembers(preview.UngroupedMembers),
				AllowBack:        true,
				AllowHome:        p.allowHome(true),
				ConfirmText:      tui.ButtonApply,
			})
			if err != nil {
				return FamilyBlastSettingsResult{}, err
			}
			if customResult.Nav == tui.NavBack {
				tuiSettings = settings
				continue
			}
			if navErr := tuiNavError(customResult.Nav, backTarget); navErr != nil {
				return FamilyBlastSettingsResult{}, navErr
			}
			return FamilyBlastSettingsResult{
				Settings:     out,
				CustomGroups: promptFamilyBlastGroupsFromTUI(customResult.CustomGroups),
			}, nil
		}
		if navErr := tuiNavError(result.Nav, backTarget); navErr != nil {
			return FamilyBlastSettingsResult{}, navErr
		}
		out := modelFamilyBlastSettingsFromTUI(result.Settings, references)
		return FamilyBlastSettingsResult{
			Settings:     out,
			CustomGroups: promptFamilyBlastGroupsFromTUI(result.CustomGroups),
		}, nil
	}
}

func tuiFamilyBlastSettingsFromModel(settings model.FamilyBlastSettings) tui.FamilyBlastSettings {
	return tui.FamilyBlastSettings{
		Enabled: settings.Enabled, GroupByDetectedPrefix: settings.GroupByDetectedPrefix, MergeAllQueries: settings.MergeAllQueries,
		MergeRowsByTarget: settings.MergeRowsByTarget, KeepBestHitPerTarget: settings.KeepBestHitPerTarget,
		PrependOnlyFirstQuery: settings.PrependOnlyFirstQuery, CustomizeGroups: settings.CustomizeGroups,
		MinimumGroupSize: strconv.Itoa(settings.MinimumGroupSize), StripLeadingSpeciesPrefix: settings.StripLeadingSpeciesPrefix,
		StripTrailingQueryIndex: settings.StripTrailingQueryIndex, StripAfterNumberSuffix: settings.StripAfterNumberSuffix,
		NormalizeInnerPunctuation: settings.NormalizeInnerPunctuation, StripTerminalSubtypeSuffix: settings.StripTerminalSubtypeSuffix,
		KeepDistinctQuerySubgroups: settings.KeepDistinctQuerySubgroups, UseUniProtReference: settings.UseUniProtReference,
		UseInterProReference: settings.UseInterProReference, RankingTieBreakerOrder: settings.RankingTieBreakerOrder,
	}
}

func modelFamilyBlastSettingsFromTUI(settings tui.FamilyBlastSettings, references model.FamilyBlastSettings) model.FamilyBlastSettings {
	out := model.FamilyBlastSettings{
		Enabled: settings.Enabled, GroupByDetectedPrefix: settings.GroupByDetectedPrefix, MergeAllQueries: settings.MergeAllQueries,
		MergeRowsByTarget: settings.MergeRowsByTarget, KeepBestHitPerTarget: settings.KeepBestHitPerTarget,
		PrependOnlyFirstQuery: settings.PrependOnlyFirstQuery, CustomizeGroups: settings.CustomizeGroups,
		MinimumGroupSize: parseIntDefault(settings.MinimumGroupSize, 2), StripLeadingSpeciesPrefix: settings.StripLeadingSpeciesPrefix,
		StripTrailingQueryIndex: settings.StripTrailingQueryIndex, StripAfterNumberSuffix: settings.StripAfterNumberSuffix,
		NormalizeInnerPunctuation: settings.NormalizeInnerPunctuation, StripTerminalSubtypeSuffix: settings.StripTerminalSubtypeSuffix,
		KeepDistinctQuerySubgroups: settings.KeepDistinctQuerySubgroups, UseUniProtReference: references.UseUniProtReference,
		UseInterProReference: references.UseInterProReference, RankingTieBreakerOrder: strings.TrimSpace(settings.RankingTieBreakerOrder),
	}
	if out.MinimumGroupSize < 2 {
		out.MinimumGroupSize = 2
	}
	return out
}

func familyBlastReferenceMessage(useUniProt bool, useInterPro bool) string {
	switch {
	case useUniProt && useInterPro:
		return "Reference evidence available: UniProt and InterPro. Merged family rows can be ranked using BLAST strength, UniProt review/length evidence, and InterPro conserved-region evidence."
	case useUniProt:
		return "Reference evidence available: UniProt only. Merged family rows can use UniProt review and canonical-length evidence; InterPro status and the automatic filter will not be available."
	case useInterPro:
		return "Reference evidence available: InterPro only. Merged family rows can use conserved-region evidence; UniProt length evidence and the automatic filter will not be available."
	default:
		return "Reference evidence available: none. Family BLAST will still group related queries, but merged-row ranking uses BLAST columns only and the automatic filter will not be available."
	}
}

type FamilyBlastGroup struct {
	Name    string
	Labels  []string
	Members []FamilyBlastMember
	Queries int
}

type FamilyBlastMember struct {
	LabelName         string
	ProteinID         string
	Aliases           []string
	OriginalLabelName string
	SourceKey         string
}

type FamilyBlastPreview struct {
	Groups           []FamilyBlastGroup
	Ungrouped        []string
	UngroupedMembers []FamilyBlastMember
}

type FamilyBlastSettingsResult struct {
	Settings     model.FamilyBlastSettings
	CustomGroups []FamilyBlastGroup
	Refresh      bool
}

func tuiFamilyBlastGroups(groups []FamilyBlastGroup) []tui.FamilyBlastGroup {
	out := make([]tui.FamilyBlastGroup, 0, len(groups))
	for _, group := range groups {
		out = append(out, tui.FamilyBlastGroup{
			Name:    group.Name,
			Labels:  append([]string(nil), group.Labels...),
			Members: tuiFamilyBlastMembers(group.Members),
			Queries: group.Queries,
		})
	}
	return out
}

func tuiFamilyBlastCustomGroups(groups []FamilyBlastGroup) []tui.FamilyBlastCustomGroup {
	out := make([]tui.FamilyBlastCustomGroup, 0, len(groups))
	for _, group := range groups {
		out = append(out, tui.FamilyBlastCustomGroup{
			Name:    strings.TrimSpace(group.Name),
			Labels:  append([]string(nil), group.Labels...),
			Members: tuiFamilyBlastMembers(group.Members),
		})
	}
	return out
}

func tuiFamilyBlastMembers(members []FamilyBlastMember) []tui.FamilyBlastMember {
	out := make([]tui.FamilyBlastMember, 0, len(members))
	for _, member := range members {
		out = append(out, tui.FamilyBlastMember{
			LabelName:         strings.TrimSpace(member.LabelName),
			ProteinID:         strings.TrimSpace(member.ProteinID),
			Aliases:           append([]string(nil), member.Aliases...),
			OriginalLabelName: strings.TrimSpace(member.OriginalLabelName),
			SourceKey:         strings.TrimSpace(member.SourceKey),
		})
	}
	return out
}

func promptFamilyBlastGroupsFromTUI(groups []tui.FamilyBlastCustomGroup) []FamilyBlastGroup {
	out := make([]FamilyBlastGroup, 0, len(groups))
	for _, group := range groups {
		members := promptFamilyBlastMembersFromTUI(group.Members)
		labels := append([]string(nil), group.Labels...)
		if len(members) > 0 {
			labels = labels[:0]
			for _, member := range members {
				if label := strings.TrimSpace(member.LabelName); label != "" {
					labels = append(labels, label)
				}
			}
		}
		out = append(out, FamilyBlastGroup{
			Name:    strings.TrimSpace(group.Name),
			Labels:  labels,
			Members: members,
			Queries: func() int {
				if len(labels) > len(members) {
					return len(labels)
				}
				return len(members)
			}(),
		})
	}
	return out
}

func promptFamilyBlastMembersFromTUI(members []tui.FamilyBlastMember) []FamilyBlastMember {
	out := make([]FamilyBlastMember, 0, len(members))
	for _, member := range members {
		out = append(out, FamilyBlastMember{
			LabelName:         strings.TrimSpace(member.LabelName),
			ProteinID:         strings.TrimSpace(member.ProteinID),
			Aliases:           append([]string(nil), member.Aliases...),
			OriginalLabelName: strings.TrimSpace(member.OriginalLabelName),
			SourceKey:         strings.TrimSpace(member.SourceKey),
		})
	}
	return out
}

func (p *Prompter) UniversalFilter(path []string) error {
	return tui.RunUniversalFilterModal(tui.UniversalFilterPage{
		Path:  path,
		Title: "New Universal Filter",
	})
}

func (p *Prompter) BlastFilterSettings(backTarget error) (BlastFilterSettingsResult, error) {
	defaults := model.DefaultBlastFilterSettings()
	if p.blastFilterSettings == (model.BlastFilterSettings{}) {
		p.blastFilterSettings = defaults
	}
	result, err := tui.RunBlastFilterModal(tui.BlastFilterPage{
		Path:        p.blastTUIPath("BLAST results", "Filter"),
		Title:       p.t("BLAST filter"),
		Message:     p.t("Set the rules for automatic row-selection suggestions. Applying the filter only checks or unchecks rows and marks suggested removals; you can still change the table manually afterward."),
		Settings:    tuiBlastFilterSettings(p.blastFilterSettings),
		AllowBack:   true,
		AllowHome:   p.allowHome(true),
		ConfirmText: tui.ButtonFilter,
	})
	if err != nil {
		return BlastFilterSettingsResult{}, err
	}
	if navErr := tuiNavError(result.Nav, backTarget); navErr != nil {
		return BlastFilterSettingsResult{}, navErr
	}
	if result.ClearFilter {
		return BlastFilterSettingsResult{Settings: p.blastFilterSettings, ClearFilter: true}, nil
	}
	settings := parseBlastFilterSettings(result.Settings)
	p.blastFilterSettings = settings
	return BlastFilterSettingsResult{Settings: settings}, nil
}

func tuiBlastFilterSettings(settings model.BlastFilterSettings) tui.BlastFilterSettings {
	defaults := model.DefaultBlastFilterSettings()
	if settings == (model.BlastFilterSettings{}) {
		settings = defaults
	}
	return tui.BlastFilterSettings{
		MinIdentityPercent:                        fmt.Sprintf("%.0f", settings.MinIdentityPercent),
		MinAlignQueryCoveragePercent:              fmt.Sprintf("%.0f", settings.MinAlignQueryCoveragePercent),
		MaxEValue:                                 formatScientificSetting(settings.MaxEValue),
		UseTargetCanonicalLengthRatio:             settings.UseTargetCanonicalLengthRatio,
		RequireTargetCanonicalLengthRatio:         settings.RequireTargetCanonicalLengthRatio,
		MinTargetCanonicalLengthPercent:           fmt.Sprintf("%.0f", settings.MinTargetCanonicalLengthPercent),
		MaxTargetCanonicalLengthPercent:           fmt.Sprintf("%.0f", settings.MaxTargetCanonicalLengthPercent),
		UseTargetQueryLengthRatio:                 settings.UseTargetQueryLengthRatio,
		RequireTargetQueryLengthRatio:             settings.RequireTargetQueryLengthRatio,
		MinTargetQueryLengthPercent:               fmt.Sprintf("%.0f", settings.MinTargetQueryLengthPercent),
		MaxTargetQueryLengthPercent:               fmt.Sprintf("%.0f", settings.MaxTargetQueryLengthPercent),
		RequireUniProtAccession:                   settings.RequireUniProtAccession,
		PreferUniProtReviewed:                     settings.PreferUniProtReviewed,
		RejectUniProtFragments:                    settings.RejectUniProtFragments,
		RejectUniProtSequenceCautions:             settings.RejectUniProtSequenceCautions,
		InterProDomainMode:                        settings.InterProDomainMode,
		RequireInterProConservedRegion:            settings.RequireInterProConservedRegion,
		AllowInterProPartial:                      settings.AllowInterProPartial,
		RejectInterProMissing:                     settings.RejectInterProMissing,
		RejectInterProUncertain:                   settings.RejectInterProUncertain,
		MinInterProCoveragePercent:                fmt.Sprintf("%.0f", settings.MinInterProCoveragePercent),
		RequireInterProCoverageWhenUsed:           settings.RequireInterProCoverageWhenUsed,
		AllowStrongBlastFallbackWithoutReferences: settings.AllowStrongBlastFallbackWithoutReferences,
		StrongBlastFallbackMinIdentityPercent:     fmt.Sprintf("%.0f", settings.StrongBlastFallbackMinIdentityPercent),
		StrongBlastFallbackMaxEValue:              formatScientificSetting(settings.StrongBlastFallbackMaxEValue),
		StrongBlastFallbackMinTargetQueryPercent:  fmt.Sprintf("%.0f", settings.StrongBlastFallbackMinTargetQueryPercent),
		StrongBlastFallbackMaxTargetQueryPercent:  fmt.Sprintf("%.0f", settings.StrongBlastFallbackMaxTargetQueryPercent),
		RequireFamilyConsensusForStrongFallback:   settings.RequireFamilyConsensusForStrongFallback,
		StrongFallbackMinFamilyConsensusSupport:   strconv.Itoa(settings.StrongFallbackMinFamilyConsensusSupport),
		StrongFallbackMinFamilyConsensusPercent:   fmt.Sprintf("%.0f", settings.StrongFallbackMinFamilyConsensusPercent),
		UseFamilySemanticAgreement:                settings.UseFamilySemanticAgreement,
		RequireFamilySemanticAgreement:            settings.RequireFamilySemanticAgreement,
		FamilySemanticMinTokenMatches:             strconv.Itoa(settings.FamilySemanticMinTokenMatches),
		FamilySemanticMinAgreementPercent:         fmt.Sprintf("%.0f", settings.FamilySemanticMinAgreementPercent),
		FamilySemanticAllowStrongReferenceBypass:  settings.FamilySemanticAllowStrongReferenceBypass,
		KeepBestIsoformPerTargetGene:              settings.KeepBestIsoformPerTargetGene,
		KeepTopHitsPerQuery:                       settings.KeepTopHitsPerQuery,
		TopHitsPerQuery:                           strconv.Itoa(settings.TopHitsPerQuery),
		RankingTieBreakerOrder:                    settings.RankingTieBreakerOrder,
		PreferHigherFilterScoreWhenRanking:        settings.PreferHigherFilterScoreWhenRanking,
		PreferLowerEValueWhenTies:                 settings.PreferLowerEValueWhenTies,
		PreferHigherIdentityWhenTies:              settings.PreferHigherIdentityWhenTies,
		PreferHigherCoverageWhenTies:              settings.PreferHigherCoverageWhenTies,
		PreferHigherReferenceScoreWhenTies:        settings.PreferHigherReferenceScoreWhenTies,
		PreferHigherBitscoreWhenTies:              settings.PreferHigherBitscoreWhenTies,
		RejectIfAnyHardRuleFails:                  settings.RejectIfAnyHardRuleFails,
		EnableSoftScore:                           settings.EnableSoftScore,
		MinSoftScore:                              strconv.Itoa(settings.MinSoftScore),
		IdentityWeight:                            strconv.Itoa(settings.IdentityWeight),
		CoverageWeight:                            strconv.Itoa(settings.CoverageWeight),
		LengthRatioWeight:                         strconv.Itoa(settings.LengthRatioWeight),
		TargetQueryLengthWeight:                   strconv.Itoa(settings.TargetQueryLengthWeight),
		InterProWeight:                            strconv.Itoa(settings.InterProWeight),
		InterProPartialWeight:                     strconv.Itoa(settings.InterProPartialWeight),
		InterProCoverageWeight:                    strconv.Itoa(settings.InterProCoverageWeight),
		UniProtReviewedWeight:                     strconv.Itoa(settings.UniProtReviewedWeight),
		UniProtAnnotationWeight:                   strconv.Itoa(settings.UniProtAnnotationWeight),
		FamilySemanticAgreementWeight:             strconv.Itoa(settings.FamilySemanticAgreementWeight),
		PenaltySequenceCaution:                    strconv.Itoa(settings.PenaltySequenceCaution),
		PenaltyFragment:                           strconv.Itoa(settings.PenaltyFragment),
		InterProPresentReferenceScore:             strconv.Itoa(settings.InterProPresentReferenceScore),
		InterProPartialReferenceScore:             strconv.Itoa(settings.InterProPartialReferenceScore),
		InterProUncertainReferenceScore:           strconv.Itoa(settings.InterProUncertainReferenceScore),
		InterProMissingReferencePenalty:           strconv.Itoa(settings.InterProMissingReferencePenalty),
		InterProCoverageReferenceDivisor:          strconv.Itoa(settings.InterProCoverageReferenceDivisor),
		UniProtAccessionReferenceScore:            strconv.Itoa(settings.UniProtAccessionReferenceScore),
		UniProtReviewedReferenceScore:             strconv.Itoa(settings.UniProtReviewedReferenceScore),
		UniProtAnnotationReferenceScore:           strconv.Itoa(settings.UniProtAnnotationReferenceScore),
		FamilySemanticReferenceScore:              strconv.Itoa(settings.FamilySemanticReferenceScore),
		FragmentReferencePenaltyMultiplier:        strconv.Itoa(settings.FragmentReferencePenaltyMultiplier),
		SequenceCautionReferencePenaltyMultiplier: strconv.Itoa(settings.SequenceCautionReferencePenaltyMultiplier),
		LengthNearDistancePercent:                 fmt.Sprintf("%.0f", settings.LengthNearDistancePercent),
		LengthNearReferenceScore:                  strconv.Itoa(settings.LengthNearReferenceScore),
		LengthAcceptableDistancePercent:           fmt.Sprintf("%.0f", settings.LengthAcceptableDistancePercent),
		LengthAcceptableReferenceScore:            strconv.Itoa(settings.LengthAcceptableReferenceScore),
		LengthFarDistancePercent:                  fmt.Sprintf("%.0f", settings.LengthFarDistancePercent),
		LengthFarReferencePenalty:                 strconv.Itoa(settings.LengthFarReferencePenalty),
	}
}

func parseBlastFilterSettings(settings tui.BlastFilterSettings) model.BlastFilterSettings {
	defaults := model.DefaultBlastFilterSettings()
	out := model.BlastFilterSettings{
		UseTargetCanonicalLengthRatio:             settings.UseTargetCanonicalLengthRatio,
		RequireTargetCanonicalLengthRatio:         settings.RequireTargetCanonicalLengthRatio,
		UseTargetQueryLengthRatio:                 settings.UseTargetQueryLengthRatio,
		RequireTargetQueryLengthRatio:             settings.RequireTargetQueryLengthRatio,
		RequireUniProtAccession:                   settings.RequireUniProtAccession,
		PreferUniProtReviewed:                     settings.PreferUniProtReviewed,
		RejectUniProtFragments:                    settings.RejectUniProtFragments,
		RejectUniProtSequenceCautions:             settings.RejectUniProtSequenceCautions,
		InterProDomainMode:                        settings.InterProDomainMode,
		RequireInterProConservedRegion:            settings.RequireInterProConservedRegion,
		AllowInterProPartial:                      settings.AllowInterProPartial,
		RejectInterProMissing:                     settings.RejectInterProMissing,
		RejectInterProUncertain:                   settings.RejectInterProUncertain,
		RequireInterProCoverageWhenUsed:           settings.RequireInterProCoverageWhenUsed,
		AllowStrongBlastFallbackWithoutReferences: settings.AllowStrongBlastFallbackWithoutReferences,
		RequireFamilyConsensusForStrongFallback:   settings.RequireFamilyConsensusForStrongFallback,
		UseFamilySemanticAgreement:                settings.UseFamilySemanticAgreement,
		RequireFamilySemanticAgreement:            settings.RequireFamilySemanticAgreement,
		FamilySemanticAllowStrongReferenceBypass:  settings.FamilySemanticAllowStrongReferenceBypass,
		KeepBestIsoformPerTargetGene:              settings.KeepBestIsoformPerTargetGene,
		KeepTopHitsPerQuery:                       settings.KeepTopHitsPerQuery,
		RankingTieBreakerOrder:                    settings.RankingTieBreakerOrder,
		PreferHigherFilterScoreWhenRanking:        settings.PreferHigherFilterScoreWhenRanking,
		PreferLowerEValueWhenTies:                 settings.PreferLowerEValueWhenTies,
		PreferHigherIdentityWhenTies:              settings.PreferHigherIdentityWhenTies,
		PreferHigherCoverageWhenTies:              settings.PreferHigherCoverageWhenTies,
		PreferHigherReferenceScoreWhenTies:        settings.PreferHigherReferenceScoreWhenTies,
		PreferHigherBitscoreWhenTies:              settings.PreferHigherBitscoreWhenTies,
		RejectIfAnyHardRuleFails:                  settings.RejectIfAnyHardRuleFails,
		EnableSoftScore:                           settings.EnableSoftScore,
	}
	out.MinIdentityPercent = parseFloatDefaultAllowZero(settings.MinIdentityPercent, defaults.MinIdentityPercent)
	out.MinAlignQueryCoveragePercent = parseFloatDefaultAllowZero(settings.MinAlignQueryCoveragePercent, defaults.MinAlignQueryCoveragePercent)
	out.MaxEValue = parseFloatDefaultAllowZero(settings.MaxEValue, defaults.MaxEValue)
	out.MinTargetCanonicalLengthPercent = parseFloatDefault(settings.MinTargetCanonicalLengthPercent, defaults.MinTargetCanonicalLengthPercent)
	out.MaxTargetCanonicalLengthPercent = parseFloatDefault(settings.MaxTargetCanonicalLengthPercent, defaults.MaxTargetCanonicalLengthPercent)
	out.MinTargetQueryLengthPercent = parseFloatDefault(settings.MinTargetQueryLengthPercent, defaults.MinTargetQueryLengthPercent)
	out.MaxTargetQueryLengthPercent = parseFloatDefault(settings.MaxTargetQueryLengthPercent, defaults.MaxTargetQueryLengthPercent)
	out.MinInterProCoveragePercent = parseFloatDefaultAllowZero(settings.MinInterProCoveragePercent, defaults.MinInterProCoveragePercent)
	out.StrongBlastFallbackMinIdentityPercent = parseFloatDefault(settings.StrongBlastFallbackMinIdentityPercent, defaults.StrongBlastFallbackMinIdentityPercent)
	out.StrongBlastFallbackMaxEValue = parseFloatDefaultAllowZero(settings.StrongBlastFallbackMaxEValue, defaults.StrongBlastFallbackMaxEValue)
	out.StrongBlastFallbackMinTargetQueryPercent = parseFloatDefault(settings.StrongBlastFallbackMinTargetQueryPercent, defaults.StrongBlastFallbackMinTargetQueryPercent)
	out.StrongBlastFallbackMaxTargetQueryPercent = parseFloatDefault(settings.StrongBlastFallbackMaxTargetQueryPercent, defaults.StrongBlastFallbackMaxTargetQueryPercent)
	out.StrongFallbackMinFamilyConsensusSupport = parseIntDefault(settings.StrongFallbackMinFamilyConsensusSupport, defaults.StrongFallbackMinFamilyConsensusSupport)
	out.StrongFallbackMinFamilyConsensusPercent = parseFloatDefault(settings.StrongFallbackMinFamilyConsensusPercent, defaults.StrongFallbackMinFamilyConsensusPercent)
	out.FamilySemanticMinTokenMatches = parseIntDefault(settings.FamilySemanticMinTokenMatches, defaults.FamilySemanticMinTokenMatches)
	out.FamilySemanticMinAgreementPercent = parseFloatDefaultAllowZero(settings.FamilySemanticMinAgreementPercent, defaults.FamilySemanticMinAgreementPercent)
	if len(parseBlastFilterRankingOrder(out.RankingTieBreakerOrder)) == 0 {
		out.RankingTieBreakerOrder = defaults.RankingTieBreakerOrder
	}
	out.TopHitsPerQuery = parseIntDefault(settings.TopHitsPerQuery, defaults.TopHitsPerQuery)
	out.MinSoftScore = parseIntDefault(settings.MinSoftScore, defaults.MinSoftScore)
	out.IdentityWeight = parseIntDefault(settings.IdentityWeight, defaults.IdentityWeight)
	out.CoverageWeight = parseIntDefault(settings.CoverageWeight, defaults.CoverageWeight)
	out.LengthRatioWeight = parseIntDefault(settings.LengthRatioWeight, defaults.LengthRatioWeight)
	out.TargetQueryLengthWeight = parseIntDefault(settings.TargetQueryLengthWeight, defaults.TargetQueryLengthWeight)
	out.InterProWeight = parseIntDefault(settings.InterProWeight, defaults.InterProWeight)
	out.InterProPartialWeight = parseIntDefault(settings.InterProPartialWeight, defaults.InterProPartialWeight)
	out.InterProCoverageWeight = parseIntDefault(settings.InterProCoverageWeight, defaults.InterProCoverageWeight)
	out.UniProtReviewedWeight = parseIntDefault(settings.UniProtReviewedWeight, defaults.UniProtReviewedWeight)
	out.UniProtAnnotationWeight = parseIntDefault(settings.UniProtAnnotationWeight, defaults.UniProtAnnotationWeight)
	out.FamilySemanticAgreementWeight = parseIntDefault(settings.FamilySemanticAgreementWeight, defaults.FamilySemanticAgreementWeight)
	out.PenaltySequenceCaution = parseIntDefault(settings.PenaltySequenceCaution, defaults.PenaltySequenceCaution)
	out.PenaltyFragment = parseIntDefault(settings.PenaltyFragment, defaults.PenaltyFragment)
	out.InterProPresentReferenceScore = parseIntDefault(settings.InterProPresentReferenceScore, defaults.InterProPresentReferenceScore)
	out.InterProPartialReferenceScore = parseIntDefault(settings.InterProPartialReferenceScore, defaults.InterProPartialReferenceScore)
	out.InterProUncertainReferenceScore = parseIntDefault(settings.InterProUncertainReferenceScore, defaults.InterProUncertainReferenceScore)
	out.InterProMissingReferencePenalty = parseIntDefault(settings.InterProMissingReferencePenalty, defaults.InterProMissingReferencePenalty)
	out.InterProCoverageReferenceDivisor = parseIntDefault(settings.InterProCoverageReferenceDivisor, defaults.InterProCoverageReferenceDivisor)
	out.UniProtAccessionReferenceScore = parseIntDefault(settings.UniProtAccessionReferenceScore, defaults.UniProtAccessionReferenceScore)
	out.UniProtReviewedReferenceScore = parseIntDefault(settings.UniProtReviewedReferenceScore, defaults.UniProtReviewedReferenceScore)
	out.UniProtAnnotationReferenceScore = parseIntDefault(settings.UniProtAnnotationReferenceScore, defaults.UniProtAnnotationReferenceScore)
	out.FamilySemanticReferenceScore = parseIntDefault(settings.FamilySemanticReferenceScore, defaults.FamilySemanticReferenceScore)
	out.FragmentReferencePenaltyMultiplier = parseIntDefault(settings.FragmentReferencePenaltyMultiplier, defaults.FragmentReferencePenaltyMultiplier)
	out.SequenceCautionReferencePenaltyMultiplier = parseIntDefault(settings.SequenceCautionReferencePenaltyMultiplier, defaults.SequenceCautionReferencePenaltyMultiplier)
	out.LengthNearDistancePercent = parseFloatDefault(settings.LengthNearDistancePercent, defaults.LengthNearDistancePercent)
	out.LengthNearReferenceScore = parseIntDefault(settings.LengthNearReferenceScore, defaults.LengthNearReferenceScore)
	out.LengthAcceptableDistancePercent = parseFloatDefault(settings.LengthAcceptableDistancePercent, defaults.LengthAcceptableDistancePercent)
	out.LengthAcceptableReferenceScore = parseIntDefault(settings.LengthAcceptableReferenceScore, defaults.LengthAcceptableReferenceScore)
	out.LengthFarDistancePercent = parseFloatDefault(settings.LengthFarDistancePercent, defaults.LengthFarDistancePercent)
	out.LengthFarReferencePenalty = parseIntDefault(settings.LengthFarReferencePenalty, defaults.LengthFarReferencePenalty)
	if out.MaxTargetCanonicalLengthPercent < out.MinTargetCanonicalLengthPercent {
		out.MaxTargetCanonicalLengthPercent = out.MinTargetCanonicalLengthPercent
	}
	if out.MaxTargetQueryLengthPercent < out.MinTargetQueryLengthPercent {
		out.MaxTargetQueryLengthPercent = out.MinTargetQueryLengthPercent
	}
	return out
}

func (p *Prompter) blastFilterSuggestion(request BlastFilterRequest) (BlastFilterSuggestion, error) {
	if BlastFilterSuggest != nil {
		return BlastFilterSuggest(request)
	}
	return defaultBlastFilterSuggestion(request), nil
}

func (p *Prompter) blastFilterSuggestionWithProgress(request BlastFilterRequest) (BlastFilterSuggestion, error) {
	total := len(request.Rows)
	if len(request.RowsByRun) > 0 {
		total = 0
		for _, rows := range request.RowsByRun {
			total += len(rows)
		}
	}
	if total <= 0 {
		return p.blastFilterSuggestion(request)
	}
	return tui.RunProgressTaskValueContext(tui.TaskPage{
		Path:        p.blastTUIPath("BLAST input", "BLAST results", "Filter"),
		Title:       "Applying BLAST filter",
		Description: "Applying the current filter settings and rebuilding row checkbox suggestions.",
		Initial:     "Preparing filter evaluation...",
		Total:       total,
		CancelError: ErrBackToRowSelection,
	}, func(ctx context.Context, update func(current int, message string)) (BlastFilterSuggestion, error) {
		update(0, "Evaluating BLAST result rows...")
		suggestion, err := p.blastFilterSuggestion(request)
		if err != nil {
			return BlastFilterSuggestion{}, err
		}
		select {
		case <-ctx.Done():
			return BlastFilterSuggestion{}, ctx.Err()
		default:
		}
		update(total, "Filter suggestions are ready.")
		return suggestion, nil
	})
}

func (p *Prompter) clearBlastFilterWithProgress(rowCount int) (blastFilterClearResult, error) {
	if rowCount <= 0 {
		return blastFilterClearResult{}, nil
	}
	return tui.RunProgressTaskValueContext(tui.TaskPage{
		Path:        p.blastTUIPath("BLAST input", "BLAST results", "Filter"),
		Title:       "Clearing BLAST filter",
		Description: "Removing filter suggestion marks and reselecting all rows.",
		Initial:     "Clearing filter marks...",
		Total:       rowCount,
		CancelError: ErrBackToRowSelection,
	}, func(ctx context.Context, update func(current int, message string)) (blastFilterClearResult, error) {
		selected := make([]bool, rowCount)
		flags := make([]bool, rowCount)
		for i := range selected {
			select {
			case <-ctx.Done():
				return blastFilterClearResult{}, ctx.Err()
			default:
			}
			selected[i] = true
			if i == len(selected)-1 || (i+1)%500 == 0 {
				update(i+1, fmt.Sprintf("Cleared filter marks... %d/%d", i+1, rowCount))
			}
		}
		_ = flags
		update(rowCount, "Filter marks cleared.")
		return blastFilterClearResult{Selected: selected, Flags: flags}, nil
	})
}

func (p *Prompter) clearBlastRunFiltersWithProgress(rowCounts []int) (blastFilterClearResult, error) {
	total := 0
	for _, count := range rowCounts {
		if count > 0 {
			total += count
		}
	}
	if total <= 0 {
		return blastFilterClearResult{}, nil
	}
	return tui.RunProgressTaskValueContext(tui.TaskPage{
		Path:        p.blastTUIPath("BLAST input", "BLAST results", "Filter"),
		Title:       "Clearing BLAST filter",
		Description: "Removing filter suggestion marks and reselecting all rows for every BLAST query.",
		Initial:     "Clearing filter marks...",
		Total:       total,
		CancelError: ErrBackToRowSelection,
	}, func(ctx context.Context, update func(current int, message string)) (blastFilterClearResult, error) {
		selectedByRun := make([][]bool, len(rowCounts))
		flagsByRun := make([][]bool, len(rowCounts))
		done := 0
		for runIndex, count := range rowCounts {
			if count < 0 {
				count = 0
			}
			selectedByRun[runIndex] = make([]bool, count)
			flagsByRun[runIndex] = make([]bool, count)
			for rowIndex := 0; rowIndex < count; rowIndex++ {
				select {
				case <-ctx.Done():
					return blastFilterClearResult{}, ctx.Err()
				default:
				}
				selectedByRun[runIndex][rowIndex] = true
				done++
				if done == total || done%500 == 0 {
					update(done, fmt.Sprintf("Cleared filter marks... %d/%d", done, total))
				}
			}
		}
		update(total, "Filter marks cleared.")
		return blastFilterClearResult{SelectedByRun: selectedByRun, FlagsByRun: flagsByRun}, nil
	})
}

func blastFilterTaskCancelled(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, tui.ErrTaskCancelled)
}

func defaultBlastFilterSuggestion(request BlastFilterRequest) BlastFilterSuggestion {
	settings := normalizeBlastFilterSettings(request.Settings)
	if len(request.RowsByRun) > 0 {
		selectedByRun := make([][]bool, len(request.RowsByRun))
		flagsByRun := make([][]bool, len(request.RowsByRun))
		workerCount := minIntPrompt(len(request.RowsByRun), maxIntPrompt(1, minIntPrompt(runtime.GOMAXPROCS(0), 8)))
		type runResult struct {
			runIndex   int
			suggestion BlastFilterSuggestion
		}
		jobs := make(chan int)
		results := make(chan runResult, len(request.RowsByRun))
		var workers sync.WaitGroup
		for range workerCount {
			workers.Add(1)
			go func() {
				defer workers.Done()
				for runIndex := range jobs {
					rows := request.RowsByRun[runIndex]
					selected := []bool(nil)
					if runIndex < len(request.SelectedByRun) {
						selected = request.SelectedByRun[runIndex]
					}
					results <- runResult{
						runIndex:   runIndex,
						suggestion: blastFilterSuggestRows(rows, selected, settings),
					}
				}
			}()
		}
		go func() {
			for runIndex := range request.RowsByRun {
				jobs <- runIndex
			}
			close(jobs)
			workers.Wait()
			close(results)
		}()
		for result := range results {
			selectedByRun[result.runIndex] = result.suggestion.Selected
			flagsByRun[result.runIndex] = result.suggestion.Flags
		}
		out := BlastFilterSuggestion{
			SelectedByRun: selectedByRun,
			FlagsByRun:    flagsByRun,
			Settings:      settings,
		}
		if request.CurrentRun >= 0 && request.CurrentRun < len(selectedByRun) {
			out.Selected = append([]bool(nil), selectedByRun[request.CurrentRun]...)
			out.Flags = append([]bool(nil), flagsByRun[request.CurrentRun]...)
		}
		return out
	}
	out := blastFilterSuggestRows(request.Rows, request.Selected, settings)
	out.Settings = settings
	return out
}

func DefaultBlastFilterSuggestion(request BlastFilterRequest) BlastFilterSuggestion {
	return defaultBlastFilterSuggestion(request)
}

func blastFilterSuggestRows(rows []model.BlastResultRow, selected []bool, settings model.BlastFilterSettings) BlastFilterSuggestion {
	prepared := prepareBlastFilterRun(rows, selected, settings)
	if settings.KeepBestIsoformPerTargetGene {
		applyBestIsoformLimit(prepared, settings)
	}
	if settings.KeepTopHitsPerQuery && settings.TopHitsPerQuery > 0 {
		applyTopHitLimit(prepared, settings)
	}
	return BlastFilterSuggestion{Selected: prepared.selected, Flags: prepared.flags, Settings: settings}
}

func normalizePromptSelection(selected []bool, length int, defaultValue bool) []bool {
	out := make([]bool, length)
	for i := range out {
		out[i] = defaultValue
	}
	if len(selected) == length {
		copy(out, selected)
	}
	return out
}

func minIntPrompt(a int, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxIntPrompt(a int, b int) int {
	if a > b {
		return a
	}
	return b
}

func evaluateBlastFilterRow(row model.BlastResultRow, settings model.BlastFilterSettings) blastFilterEvaluation {
	evaluation := blastFilterEvaluation{EValue: parseScientificFloat(row.EValue, 1e300)}
	hardFailed := false
	identity := row.PercentIdentity
	if settings.MinIdentityPercent <= 0 {
		// The default filter is calibrated around length and conserved-region evidence.
		// Identity can still be enabled as an extra strict hard rule by setting a value.
	} else if identity >= settings.MinIdentityPercent {
		evaluation.Score += settings.IdentityWeight
	} else {
		hardFailed = true
	}
	coverage := blastRowQueryCoverage(row)
	evaluation.QueryCoverage = coverage
	if settings.MinAlignQueryCoveragePercent <= 0 {
		// Query coverage can be enabled as an extra strict hard rule by setting a value.
	} else if coverage >= settings.MinAlignQueryCoveragePercent {
		evaluation.Score += settings.CoverageWeight
	} else {
		hardFailed = true
	}
	if settings.MaxEValue > 0 && evaluation.EValue > settings.MaxEValue {
		hardFailed = true
	}
	if settings.UseTargetCanonicalLengthRatio {
		ratio := parseFirstFloat(row.TargetUniProtCanonicalLengthPercent)
		if ratio > 0 {
			if ratio >= settings.MinTargetCanonicalLengthPercent && ratio <= settings.MaxTargetCanonicalLengthPercent {
				evaluation.Score += settings.LengthRatioWeight
			} else {
				hardFailed = true
			}
		} else if settings.RequireTargetCanonicalLengthRatio {
			hardFailed = true
		}
	}
	if settings.UseTargetQueryLengthRatio {
		targetQueryRatio := blastTargetQueryLengthRatio(row)
		if targetQueryRatio > 0 {
			if targetQueryRatio >= settings.MinTargetQueryLengthPercent && targetQueryRatio <= settings.MaxTargetQueryLengthPercent {
				evaluation.Score += settings.TargetQueryLengthWeight
			} else {
				hardFailed = true
			}
		} else if settings.RequireTargetQueryLengthRatio {
			hardFailed = true
		}
	}
	if settings.RequireUniProtAccession && strings.TrimSpace(row.UniProtAccession) == "" {
		hardFailed = true
	}
	if settings.PreferUniProtReviewed && strings.EqualFold(strings.TrimSpace(row.UniProtReviewed), "reviewed") {
		evaluation.Score += settings.UniProtReviewedWeight
	}
	if hasUniProtAnnotation(row) {
		evaluation.Score += settings.UniProtAnnotationWeight
	}
	if settings.UseFamilySemanticAgreement && blastRowHasSemanticTokens(row) && row.FamilySemanticAnnotationMatchCount > 0 {
		evaluation.Score += settings.FamilySemanticAgreementWeight
	}
	if settings.UseFamilySemanticAgreement && settings.RequireFamilySemanticAgreement && blastRowHasSemanticTokens(row) && blastRowHasSemanticReferenceSurface(row) && !blastRowHasSemanticAgreement(row, settings) {
		if !(settings.FamilySemanticAllowStrongReferenceBypass && !blastRowHasSemanticReferenceSurface(row) && blastFilterReferenceScore(row, settings) >= strongReferenceBypassScore(settings)) {
			hardFailed = true
		}
	}
	if settings.RejectUniProtFragments && isTruthyAnnotation(row.UniProtFragment) {
		hardFailed = true
		evaluation.Score -= settings.PenaltyFragment
	}
	if settings.RejectUniProtSequenceCautions && strings.TrimSpace(row.UniProtSequenceCaution) != "" {
		hardFailed = true
		evaluation.Score -= settings.PenaltySequenceCaution
	}
	status := strings.ToLower(strings.TrimSpace(row.InterProConservedRegionStatus))
	switch strings.ToLower(strings.TrimSpace(settings.InterProDomainMode)) {
	case "off":
	case "conserved_region":
		switch status {
		case "present":
			evaluation.Score += settings.InterProWeight
		case "partial":
			if settings.AllowInterProPartial {
				evaluation.Score += settings.InterProPartialWeight
			}
			if settings.RequireInterProConservedRegion && !settings.AllowInterProPartial {
				hardFailed = true
			}
		case "missing":
			if settings.RejectInterProMissing || settings.RequireInterProConservedRegion {
				hardFailed = true
			}
		case "uncertain":
			if settings.RejectInterProUncertain || settings.RequireInterProConservedRegion {
				hardFailed = true
			}
		case "":
			if settings.RequireInterProConservedRegion || settings.RejectInterProMissing {
				hardFailed = true
			}
		}
	case "family_consensus_domain", "any_domain":
		if blastRowHasAnyInterProDomain(row) {
			evaluation.Score += settings.InterProWeight
		} else {
			hardFailed = true
		}
	default:
		if blastRowHasAnyInterProDomain(row) {
			evaluation.Score += settings.InterProWeight
		}
	}
	if settings.MinInterProCoveragePercent > 0 {
		coverage := parseFirstFloat(row.InterProCoveragePercent)
		if coverage > 0 {
			if coverage >= settings.MinInterProCoveragePercent {
				evaluation.Score += settings.InterProCoverageWeight
			} else {
				hardFailed = true
			}
		} else if settings.RequireInterProCoverageWhenUsed {
			hardFailed = true
		}
	}
	if hardFailed && settings.AllowStrongBlastFallbackWithoutReferences && blastRowMissingReferenceAnchors(row) && blastRowMeetsStrongFallback(row, evaluation.EValue, settings) {
		hardFailed = false
	}
	if settings.RejectIfAnyHardRuleFails && hardFailed {
		evaluation.Reject = true
	}
	if settings.EnableSoftScore && evaluation.Score < settings.MinSoftScore {
		evaluation.Reject = true
	}
	evaluation.ReferenceScore = blastFilterReferenceScore(row, settings)
	return evaluation
}

func blastRowMissingReferenceAnchors(row model.BlastResultRow) bool {
	return strings.TrimSpace(row.UniProtAccession) == "" && strings.TrimSpace(row.InterProConservedRegionStatus) == ""
}

func blastRowMeetsStrongFallback(row model.BlastResultRow, eValue float64, settings model.BlastFilterSettings) bool {
	if row.PercentIdentity < settings.StrongBlastFallbackMinIdentityPercent {
		return false
	}
	if settings.StrongBlastFallbackMaxEValue > 0 && eValue > settings.StrongBlastFallbackMaxEValue {
		return false
	}
	ratio := blastTargetQueryLengthRatio(row)
	if ratio <= 0 {
		return false
	}
	if ratio < settings.StrongBlastFallbackMinTargetQueryPercent || ratio > settings.StrongBlastFallbackMaxTargetQueryPercent {
		return false
	}
	if settings.RequireFamilyConsensusForStrongFallback && !blastRowMeetsStrongFallbackConsensus(row, settings) {
		return false
	}
	return true
}

func blastRowMeetsStrongFallbackConsensus(row model.BlastResultRow, settings model.BlastFilterSettings) bool {
	support := row.FamilyConsensusSupport
	if support < settings.StrongFallbackMinFamilyConsensusSupport {
		return false
	}
	if settings.StrongFallbackMinFamilyConsensusPercent <= 0 {
		return true
	}
	coverage := parseFirstFloat(row.FamilyConsensusCoveragePercent)
	return coverage >= settings.StrongFallbackMinFamilyConsensusPercent
}

func blastTargetQueryLengthRatio(row model.BlastResultRow) float64 {
	if row.TargetLength <= 0 || row.QueryLength <= 0 {
		return 0
	}
	return float64(row.TargetLength) / float64(row.QueryLength) * 100
}

func blastRowHasAnyInterProDomain(row model.BlastResultRow) bool {
	for _, value := range []string{
		row.InterProConservedRegionStatus,
		row.InterProAccessions,
		row.InterProSignatureAccessions,
		row.InterProPfamAccessions,
		row.PfamDomain,
		row.UniProtPfam,
		row.UniProtInterPro,
		row.UniProtDomain,
	} {
		if strings.TrimSpace(value) != "" && !strings.EqualFold(strings.TrimSpace(value), "missing") {
			return true
		}
	}
	return false
}

func prepareBlastFilterRun(rows []model.BlastResultRow, selected []bool, settings model.BlastFilterSettings) blastFilterPreparedRun {
	outSelected := normalizePromptSelection(nil, len(rows), true)
	flags := make([]bool, len(rows))
	evaluations := make([]blastFilterEvaluation, len(rows))
	for i, row := range rows {
		evaluations[i] = evaluateBlastFilterRow(row, settings)
		flags[i] = evaluations[i].Reject
		if flags[i] {
			outSelected[i] = false
		}
	}
	return blastFilterPreparedRun{
		rows:         rows,
		selected:     outSelected,
		flags:        flags,
		evaluations:  evaluations,
		rankingOrder: blastFilterRankingOrder(settings),
	}
}

func applyTopHitLimit(run blastFilterPreparedRun, settings model.BlastFilterSettings) {
	groups := make(map[string][]int, len(run.rows))
	for i, row := range run.rows {
		key := blastFilterQueryKey(row)
		groups[key] = append(groups[key], i)
	}
	for _, indexes := range groups {
		sortBlastFilterIndexes(run, indexes, settings)
		kept := 0
		for _, index := range indexes {
			if run.flags[index] {
				continue
			}
			kept++
			if kept > settings.TopHitsPerQuery {
				run.flags[index] = true
				run.selected[index] = false
			}
		}
	}
}

func applyBestIsoformLimit(run blastFilterPreparedRun, settings model.BlastFilterSettings) {
	groups := make(map[string][]int, len(run.rows))
	for i, row := range run.rows {
		key := blastFilterTargetGeneKey(row)
		if key == "" {
			continue
		}
		groups[key] = append(groups[key], i)
	}
	for _, indexes := range groups {
		if len(indexes) <= 1 {
			continue
		}
		sortBlastFilterIndexes(run, indexes, settings)
		kept := false
		for _, index := range indexes {
			if run.flags[index] {
				continue
			}
			if !kept {
				kept = true
				continue
			}
			run.flags[index] = true
			run.selected[index] = false
		}
	}
}

func sortBlastFilterIndexes(run blastFilterPreparedRun, indexes []int, settings model.BlastFilterSettings) {
	sort.SliceStable(indexes, func(i, j int) bool {
		return blastFilterIndexLess(run, indexes[i], indexes[j], settings)
	})
}

func blastFilterIndexLess(run blastFilterPreparedRun, leftIndex int, rightIndex int, settings model.BlastFilterSettings) bool {
	left := run.evaluations[leftIndex]
	right := run.evaluations[rightIndex]
	if left.Reject != right.Reject {
		return !left.Reject
	}
	for _, field := range run.rankingOrder {
		switch field {
		case "score":
			if settings.PreferHigherFilterScoreWhenRanking && left.Score != right.Score {
				return left.Score > right.Score
			}
		case "identity":
			if settings.PreferHigherIdentityWhenTies && run.rows[leftIndex].PercentIdentity != run.rows[rightIndex].PercentIdentity {
				return run.rows[leftIndex].PercentIdentity > run.rows[rightIndex].PercentIdentity
			}
		case "coverage":
			if settings.PreferHigherCoverageWhenTies && left.QueryCoverage != right.QueryCoverage {
				return left.QueryCoverage > right.QueryCoverage
			}
		case "reference":
			if settings.PreferHigherReferenceScoreWhenTies && left.ReferenceScore != right.ReferenceScore {
				return left.ReferenceScore > right.ReferenceScore
			}
		case "evalue":
			if settings.PreferLowerEValueWhenTies && left.EValue != right.EValue {
				return left.EValue < right.EValue
			}
		case "bitscore":
			if settings.PreferHigherBitscoreWhenTies && run.rows[leftIndex].Bitscore != run.rows[rightIndex].Bitscore {
				return run.rows[leftIndex].Bitscore > run.rows[rightIndex].Bitscore
			}
		}
	}
	return leftIndex < rightIndex
}

func blastFilterRankingOrder(settings model.BlastFilterSettings) []string {
	order := parseBlastFilterRankingOrder(settings.RankingTieBreakerOrder)
	if len(order) == 0 {
		order = parseBlastFilterRankingOrder(model.DefaultBlastFilterSettings().RankingTieBreakerOrder)
	}
	return order
}

func parseBlastFilterRankingOrder(value string) []string {
	known := map[string]bool{
		"score":     true,
		"identity":  true,
		"coverage":  true,
		"reference": true,
		"evalue":    true,
		"bitscore":  true,
	}
	seen := make(map[string]bool, len(known))
	out := make([]string, 0, len(known))
	for _, part := range strings.Split(value, ",") {
		part = strings.ToLower(strings.TrimSpace(part))
		part = strings.ReplaceAll(part, "-", "")
		part = strings.ReplaceAll(part, "_", "")
		switch part {
		case "filter", "filterscore", "softscore", "hardscore":
			part = "score"
		case "querycoverage", "aligncoverage", "alignquerycoverage":
			part = "coverage"
		case "ref", "referencescore", "externalevidence", "evidence":
			part = "reference"
		case "eval", "e-value", "e_value":
			part = "evalue"
		case "bit", "bit-score", "bit_score":
			part = "bitscore"
		}
		if !known[part] || seen[part] {
			continue
		}
		seen[part] = true
		out = append(out, part)
	}
	return out
}

func blastFilterReferenceScore(row model.BlastResultRow, settings model.BlastFilterSettings) int {
	score := 0
	switch strings.ToLower(strings.TrimSpace(row.InterProConservedRegionStatus)) {
	case "present":
		score += settings.InterProPresentReferenceScore
	case "partial":
		score += settings.InterProPartialReferenceScore
	case "uncertain":
		score += settings.InterProUncertainReferenceScore
	case "missing":
		score -= settings.InterProMissingReferencePenalty
	}
	if coverage := parseFirstFloat(row.InterProCoveragePercent); coverage > 0 && settings.InterProCoverageReferenceDivisor > 0 {
		score += int(coverage / float64(settings.InterProCoverageReferenceDivisor))
	}
	if strings.TrimSpace(row.UniProtAccession) != "" {
		score += settings.UniProtAccessionReferenceScore
	}
	if strings.EqualFold(strings.TrimSpace(row.UniProtReviewed), "reviewed") {
		score += settings.UniProtReviewedReferenceScore
	}
	if hasUniProtAnnotation(row) {
		score += settings.UniProtAnnotationReferenceScore
	}
	if settings.UseFamilySemanticAgreement && blastRowHasSemanticTokens(row) && blastRowHasSemanticAgreement(row, settings) {
		score += settings.FamilySemanticReferenceScore
	}
	if isTruthyAnnotation(row.UniProtFragment) {
		score -= settings.PenaltyFragment * settings.FragmentReferencePenaltyMultiplier
	}
	if strings.TrimSpace(row.UniProtSequenceCaution) != "" {
		score -= settings.PenaltySequenceCaution * settings.SequenceCautionReferencePenaltyMultiplier
	}
	if ratio := parseFirstFloat(row.TargetUniProtCanonicalLengthPercent); ratio > 0 {
		distance := ratio - 100
		if distance < 0 {
			distance = -distance
		}
		switch {
		case distance <= settings.LengthNearDistancePercent:
			score += settings.LengthNearReferenceScore
		case distance <= settings.LengthAcceptableDistancePercent:
			score += settings.LengthAcceptableReferenceScore
		case distance >= settings.LengthFarDistancePercent:
			score -= settings.LengthFarReferencePenalty
		}
	}
	return score
}

func blastRowHasSemanticAgreement(row model.BlastResultRow, settings model.BlastFilterSettings) bool {
	if !blastRowHasSemanticTokens(row) {
		return true
	}
	if row.FamilySemanticAnnotationMatchCount < settings.FamilySemanticMinTokenMatches {
		return false
	}
	if settings.FamilySemanticMinAgreementPercent <= 0 {
		return true
	}
	return parseFirstFloat(row.FamilySemanticAgreementPercent) >= settings.FamilySemanticMinAgreementPercent
}

func blastRowHasSemanticTokens(row model.BlastResultRow) bool {
	return strings.TrimSpace(row.FamilySemanticTokens) != "" || strings.TrimSpace(row.FamilySemanticAliasTokens) != ""
}

func blastRowHasSemanticReferenceSurface(row model.BlastResultRow) bool {
	for _, value := range []string{
		row.UniProtProteinName,
		row.UniProtEntryName,
		row.UniProtGeneNames,
		row.UniProtKeywords,
		row.UniProtFunction,
		row.UniProtCatalyticActivity,
		row.UniProtPathway,
		row.UniProtDomain,
		row.UniProtInterPro,
		row.PfamDomain,
		row.InterProEntryName,
	} {
		if strings.TrimSpace(value) != "" {
			return true
		}
	}
	return false
}

func strongReferenceBypassScore(settings model.BlastFilterSettings) int {
	score := settings.InterProPresentReferenceScore + settings.UniProtAccessionReferenceScore + settings.UniProtAnnotationReferenceScore
	if score <= 0 {
		return 100
	}
	return score
}

func blastFilterTargetGeneKey(row model.BlastResultRow) string {
	for _, value := range []string{row.Protein, row.SubjectID, row.TranscriptID, row.SequenceID, row.GeneReportURL} {
		value = strings.ToLower(strings.TrimSpace(value))
		if value == "" {
			continue
		}
		value = strings.TrimSuffix(value, "/")
		if slash := strings.LastIndex(value, "/"); slash >= 0 && slash < len(value)-1 {
			value = value[slash+1:]
		}
		value = strings.TrimSpace(value)
		value = regexp.MustCompile(`(?i)_t\d+$`).ReplaceAllString(value, "")
		value = regexp.MustCompile(`(?i)[._-]t\d+$`).ReplaceAllString(value, "")
		value = regexp.MustCompile(`(?i)\.\d+$`).ReplaceAllString(value, "")
		if value != "" {
			return value
		}
	}
	return ""
}

func blastFilterQueryKey(row model.BlastResultRow) string {
	for _, value := range []string{row.QueryID, row.LabelName} {
		value = strings.TrimSpace(value)
		if value != "" {
			return strings.ToLower(value)
		}
	}
	return "query"
}

func blastRowQueryCoverage(row model.BlastResultRow) float64 {
	if row.AlignQueryLengthPercent > 0 {
		return row.AlignQueryLengthPercent
	}
	if row.QueryLength > 0 && row.AlignLength > 0 {
		return float64(row.AlignLength) / float64(row.QueryLength) * 100
	}
	if row.QueryLength > 0 {
		if span := coordinateSpanPrompt(row.QueryFrom, row.QueryTo); span > 0 {
			return float64(span) / float64(row.QueryLength) * 100
		}
	}
	return 0
}

func hasUniProtAnnotation(row model.BlastResultRow) bool {
	for _, value := range []string{row.UniProtProteinName, row.UniProtGeneNames, row.UniProtKeywords, row.UniProtEC, row.UniProtGO, row.UniProtFunction, row.UniProtCatalyticActivity, row.UniProtPathway} {
		if strings.TrimSpace(value) != "" {
			return true
		}
	}
	return false
}

func isTruthyAnnotation(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "false", "no", "0", "none", "not fragment":
		return false
	default:
		return true
	}
}

func parseFirstFloat(value string) float64 {
	return parseScientificFloat(value, 0)
}

func parseScientificFloat(value string, fallback float64) float64 {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	match := numericValuePattern.FindString(value)
	if match == "" {
		return fallback
	}
	parsed, err := strconv.ParseFloat(match, 64)
	if err != nil {
		return fallback
	}
	return parsed
}

func coordinateSpanPrompt(from int, to int) int {
	if from <= 0 || to <= 0 {
		return 0
	}
	if from > to {
		from, to = to, from
	}
	return to - from + 1
}

func normalizeBlastFilterSettings(settings model.BlastFilterSettings) model.BlastFilterSettings {
	defaults := model.DefaultBlastFilterSettings()
	if settings == (model.BlastFilterSettings{}) {
		settings = defaults
	}
	if settings.MinIdentityPercent < 0 {
		settings.MinIdentityPercent = defaults.MinIdentityPercent
	}
	if settings.MinAlignQueryCoveragePercent < 0 {
		settings.MinAlignQueryCoveragePercent = defaults.MinAlignQueryCoveragePercent
	}
	if settings.MaxEValue < 0 {
		settings.MaxEValue = defaults.MaxEValue
	}
	if settings.MinTargetCanonicalLengthPercent <= 0 {
		settings.MinTargetCanonicalLengthPercent = defaults.MinTargetCanonicalLengthPercent
	}
	if settings.MaxTargetCanonicalLengthPercent <= 0 {
		settings.MaxTargetCanonicalLengthPercent = defaults.MaxTargetCanonicalLengthPercent
	}
	if settings.MaxTargetCanonicalLengthPercent < settings.MinTargetCanonicalLengthPercent {
		settings.MaxTargetCanonicalLengthPercent = settings.MinTargetCanonicalLengthPercent
	}
	if !settings.UseTargetCanonicalLengthRatio {
		settings.RequireTargetCanonicalLengthRatio = false
	}
	if settings.MinTargetQueryLengthPercent <= 0 {
		settings.MinTargetQueryLengthPercent = defaults.MinTargetQueryLengthPercent
	}
	if settings.MaxTargetQueryLengthPercent <= 0 {
		settings.MaxTargetQueryLengthPercent = defaults.MaxTargetQueryLengthPercent
	}
	if settings.MaxTargetQueryLengthPercent < settings.MinTargetQueryLengthPercent {
		settings.MaxTargetQueryLengthPercent = settings.MinTargetQueryLengthPercent
	}
	if !settings.UseTargetQueryLengthRatio {
		settings.RequireTargetQueryLengthRatio = false
	}
	if strings.TrimSpace(settings.InterProDomainMode) == "" {
		settings.InterProDomainMode = defaults.InterProDomainMode
	}
	if settings.TopHitsPerQuery <= 0 {
		settings.TopHitsPerQuery = defaults.TopHitsPerQuery
	}
	if settings.FamilySemanticMinTokenMatches <= 0 {
		settings.FamilySemanticMinTokenMatches = defaults.FamilySemanticMinTokenMatches
	}
	if settings.MinSoftScore <= 0 {
		settings.MinSoftScore = defaults.MinSoftScore
	}
	if len(parseBlastFilterRankingOrder(settings.RankingTieBreakerOrder)) == 0 {
		settings.RankingTieBreakerOrder = defaults.RankingTieBreakerOrder
	}
	if settings.IdentityWeight <= 0 {
		settings.IdentityWeight = defaults.IdentityWeight
	}
	if settings.CoverageWeight <= 0 {
		settings.CoverageWeight = defaults.CoverageWeight
	}
	if settings.LengthRatioWeight <= 0 {
		settings.LengthRatioWeight = defaults.LengthRatioWeight
	}
	if settings.TargetQueryLengthWeight <= 0 {
		settings.TargetQueryLengthWeight = defaults.TargetQueryLengthWeight
	}
	if settings.InterProWeight <= 0 {
		settings.InterProWeight = defaults.InterProWeight
	}
	if settings.InterProPartialWeight <= 0 {
		settings.InterProPartialWeight = defaults.InterProPartialWeight
	}
	if settings.InterProCoverageWeight <= 0 {
		settings.InterProCoverageWeight = defaults.InterProCoverageWeight
	}
	if settings.UniProtReviewedWeight <= 0 {
		settings.UniProtReviewedWeight = defaults.UniProtReviewedWeight
	}
	if settings.UniProtAnnotationWeight <= 0 {
		settings.UniProtAnnotationWeight = defaults.UniProtAnnotationWeight
	}
	if settings.FamilySemanticAgreementWeight <= 0 {
		settings.FamilySemanticAgreementWeight = defaults.FamilySemanticAgreementWeight
	}
	if settings.PenaltySequenceCaution <= 0 {
		settings.PenaltySequenceCaution = defaults.PenaltySequenceCaution
	}
	if settings.PenaltyFragment <= 0 {
		settings.PenaltyFragment = defaults.PenaltyFragment
	}
	if settings.InterProPresentReferenceScore <= 0 {
		settings.InterProPresentReferenceScore = defaults.InterProPresentReferenceScore
	}
	if settings.InterProPartialReferenceScore <= 0 {
		settings.InterProPartialReferenceScore = defaults.InterProPartialReferenceScore
	}
	if settings.InterProUncertainReferenceScore <= 0 {
		settings.InterProUncertainReferenceScore = defaults.InterProUncertainReferenceScore
	}
	if settings.InterProMissingReferencePenalty <= 0 {
		settings.InterProMissingReferencePenalty = defaults.InterProMissingReferencePenalty
	}
	if settings.InterProCoverageReferenceDivisor <= 0 {
		settings.InterProCoverageReferenceDivisor = defaults.InterProCoverageReferenceDivisor
	}
	if settings.UniProtAccessionReferenceScore <= 0 {
		settings.UniProtAccessionReferenceScore = defaults.UniProtAccessionReferenceScore
	}
	if settings.UniProtReviewedReferenceScore <= 0 {
		settings.UniProtReviewedReferenceScore = defaults.UniProtReviewedReferenceScore
	}
	if settings.UniProtAnnotationReferenceScore <= 0 {
		settings.UniProtAnnotationReferenceScore = defaults.UniProtAnnotationReferenceScore
	}
	if settings.FamilySemanticReferenceScore <= 0 {
		settings.FamilySemanticReferenceScore = defaults.FamilySemanticReferenceScore
	}
	if settings.FragmentReferencePenaltyMultiplier <= 0 {
		settings.FragmentReferencePenaltyMultiplier = defaults.FragmentReferencePenaltyMultiplier
	}
	if settings.SequenceCautionReferencePenaltyMultiplier <= 0 {
		settings.SequenceCautionReferencePenaltyMultiplier = defaults.SequenceCautionReferencePenaltyMultiplier
	}
	if settings.LengthNearDistancePercent <= 0 {
		settings.LengthNearDistancePercent = defaults.LengthNearDistancePercent
	}
	if settings.LengthNearReferenceScore <= 0 {
		settings.LengthNearReferenceScore = defaults.LengthNearReferenceScore
	}
	if settings.LengthAcceptableDistancePercent <= 0 {
		settings.LengthAcceptableDistancePercent = defaults.LengthAcceptableDistancePercent
	}
	if settings.LengthAcceptableReferenceScore <= 0 {
		settings.LengthAcceptableReferenceScore = defaults.LengthAcceptableReferenceScore
	}
	if settings.LengthFarDistancePercent <= 0 {
		settings.LengthFarDistancePercent = defaults.LengthFarDistancePercent
	}
	if settings.LengthFarReferencePenalty <= 0 {
		settings.LengthFarReferencePenalty = defaults.LengthFarReferencePenalty
	}
	if settings.LengthAcceptableDistancePercent < settings.LengthNearDistancePercent {
		settings.LengthAcceptableDistancePercent = settings.LengthNearDistancePercent
	}
	if settings.LengthFarDistancePercent < settings.LengthAcceptableDistancePercent {
		settings.LengthFarDistancePercent = settings.LengthAcceptableDistancePercent
	}
	return settings
}

func blastRowsHaveAllExternalReferences(rows []model.BlastResultRow) bool {
	if len(rows) == 0 {
		return false
	}
	for _, row := range rows {
		if !row.UniProtReferenceEnabled || !row.InterProReferenceEnabled {
			return false
		}
	}
	return true
}

func blastRunsHaveAllExternalReferences(runs []BlastRunView) bool {
	hasRows := false
	for _, run := range runs {
		if len(run.Rows) == 0 {
			continue
		}
		hasRows = true
		if !blastRowsHaveAllExternalReferences(run.Rows) {
			return false
		}
	}
	return hasRows
}

func blastRunRows(runs []BlastRunView) [][]model.BlastResultRow {
	out := make([][]model.BlastResultRow, len(runs))
	for i, run := range runs {
		out[i] = run.Rows
	}
	return out
}

func parseInterProSettings(settings tui.InterProConservedRegionSettings) model.InterProConservedRegionSettings {
	defaults := model.DefaultInterProConservedRegionSettings()
	out := model.InterProConservedRegionSettings{
		CompareWithQuery:      settings.CompareWithQuery,
		UsePfamAccession:      settings.UsePfamAccession,
		UseInterProAccession:  settings.UseInterProAccession,
		UseSignatureAccession: settings.UseSignatureAccession,
		UseEntryType:          settings.UseEntryType,
		UseEntryName:          settings.UseEntryName,
		UseCoverage:           settings.UseCoverage,
		UseMatchRegions:       settings.UseMatchRegions,
	}
	out.PresentMinCoverage = parseFloatDefault(settings.PresentMinCoverage, defaults.PresentMinCoverage)
	out.PartialMinCoverage = parseFloatDefault(settings.PartialMinCoverage, defaults.PartialMinCoverage)
	out.PresentMinMatchedItems = parseIntDefault(settings.PresentMinMatchedItems, defaults.PresentMinMatchedItems)
	out.PartialMinMatchedItems = parseIntDefault(settings.PartialMinMatchedItems, defaults.PartialMinMatchedItems)
	return out
}

func parseFloatDefault(value string, fallback float64) float64 {
	parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

func formatScientificSetting(value float64) string {
	if value <= 0 {
		return ""
	}
	if value < 0.001 || value >= 100000 {
		return strconv.FormatFloat(value, 'e', -1, 64)
	}
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func parseFloatDefaultAllowZero(value string, fallback float64) float64 {
	parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil || parsed < 0 {
		return fallback
	}
	return parsed
}

func parseIntDefault(value string, fallback int) int {
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

func (p *Prompter) SearchAndSelectSpecies(candidates []model.SpeciesCandidate, searchFn func(string) []model.SpeciesCandidate) (model.SpeciesCandidate, error) {
	choices := make([]tui.Choice, 0, len(candidates))
	choiceByKey := make(map[string]model.SpeciesCandidate, len(candidates))
	for i, candidate := range candidates {
		key := strconv.Itoa(i)
		choiceByKey[key] = candidate
		choices = append(choices, tui.Choice{
			Value:       key,
			Label:       candidate.DisplayLabel(),
			Description: strings.TrimSpace(candidate.JBrowseName + targetIDLabel(candidate.ProteomeID)),
		})
	}
	result, err := tui.RunSearchPage(tui.SearchPage{
		Path:        p.tuiPath("Startup", "Species search"),
		Title:       p.t("Species search"),
		Description: p.t("Search and select one species on the same page."),
		Label:       p.t("Keyword"),
		Choices:     choices,
		AllowBack:   true,
		AllowHome:   p.allowHome(true),
		Hints:       []string{p.t("You can search by abbreviated name, full scientific name, or common name.")},
		Filter: func(query string, _ []tui.Choice) []tui.Choice {
			matches := searchFn(query)
			out := make([]tui.Choice, 0, len(matches))
			for _, candidate := range matches {
				for key, original := range choiceByKey {
					if original.JBrowseName == candidate.JBrowseName && original.GenomeLabel == candidate.GenomeLabel {
						out = append(out, tui.Choice{
							Value:       key,
							Label:       candidate.DisplayLabel(),
							Description: strings.TrimSpace(candidate.JBrowseName + targetIDLabel(candidate.ProteomeID)),
						})
						break
					}
				}
			}
			return out
		},
	})
	if err != nil {
		return model.SpeciesCandidate{}, err
	}
	if result.Nav == tui.NavBack || result.Nav == tui.NavHome {
		return model.SpeciesCandidate{}, ErrBackToDatabaseSelection
	}
	if result.Nav == tui.NavExit {
		return model.SpeciesCandidate{}, ErrExitRequested
	}
	candidate, ok := choiceByKey[result.Value]
	if !ok {
		return model.SpeciesCandidate{}, ErrExitRequested
	}
	return candidate, nil

}

func (p *Prompter) SearchAndSelectFamily(candidates []model.SpeciesCandidate, searchFn func(string) []model.SpeciesCandidate) (model.SpeciesCandidate, error) {
	return p.SearchAndSelectFamilyWithProvider(candidates, func(keyword string, scope []model.SpeciesCandidate) []model.SpeciesCandidate {
		if len(scope) == 0 {
			return searchFn(keyword)
		}
		matches := searchFn(keyword)
		allowed := make(map[string]model.SpeciesCandidate, len(scope))
		for _, candidate := range scope {
			allowed[familyCandidateStableKey(candidate)] = candidate
		}
		out := make([]model.SpeciesCandidate, 0, len(matches))
		for _, candidate := range matches {
			if scoped, ok := allowed[familyCandidateStableKey(candidate)]; ok {
				out = append(out, scoped)
			}
		}
		return out
	})
}

func (p *Prompter) SearchAndSelectFamilyWithProvider(candidates []model.SpeciesCandidate, searchFn FamilySearchProvider) (model.SpeciesCandidate, error) {
	if candidate, ok, err := p.searchAndSelectFamilyHierarchical(candidates, searchFn); ok || err != nil {
		return candidate, err
	}
	candidates = append([]model.SpeciesCandidate(nil), candidates...)
	choices := make([]tui.Choice, 0, len(candidates))
	choiceByKey := make(map[string]model.SpeciesCandidate, len(candidates))
	for i, candidate := range candidates {
		key := strconv.Itoa(i)
		choiceByKey[key] = candidate
		choices = append(choices, tui.Choice{
			Value:       key,
			Label:       candidate.DisplayLabel(),
			Description: strings.TrimSpace(candidate.JBrowseName + targetIDLabel(candidate.ProteomeID)),
		})
	}
	result, err := tui.RunSearchPage(tui.SearchPage{
		Path:        p.tuiPath("Startup", "TAIR family search"),
		Title:       p.t("TAIR family search"),
		Description: p.t("Search and select one TAIR family or subfamily on the same page."),
		Label:       p.t("Keyword"),
		Choices:     choices,
		AllowBack:   true,
		AllowHome:   p.allowHome(true),
		Hints:       []string{p.t("Search family names or identifiers, then choose one candidate. Short names are shown first; full names stay in the candidate details.")},
		Filter: func(query string, _ []tui.Choice) []tui.Choice {
			matches := searchFn(query, candidates)
			out := make([]tui.Choice, 0, len(matches))
			for _, candidate := range matches {
				for key, original := range choiceByKey {
					if familyCandidateStableKey(original) == familyCandidateStableKey(candidate) {
						out = append(out, tui.Choice{
							Value:       key,
							Label:       candidate.DisplayLabel(),
							Description: strings.TrimSpace(candidate.JBrowseName + targetIDLabel(candidate.ProteomeID)),
						})
						break
					}
				}
			}
			return out
		},
	})
	if err != nil {
		return model.SpeciesCandidate{}, err
	}
	if result.Nav == tui.NavBack || result.Nav == tui.NavHome {
		return model.SpeciesCandidate{}, ErrBackToDatabaseSelection
	}
	if result.Nav == tui.NavExit {
		return model.SpeciesCandidate{}, ErrExitRequested
	}
	candidate, ok := choiceByKey[result.Value]
	if !ok {
		return model.SpeciesCandidate{}, ErrExitRequested
	}
	return candidate, nil
}

func (p *Prompter) searchAndSelectFamilyHierarchical(candidates []model.SpeciesCandidate, searchFn FamilySearchProvider) (model.SpeciesCandidate, bool, error) {
	candidates = append([]model.SpeciesCandidate(nil), candidates...)
	hasHierarchy := false
	childrenByParent := make(map[string][]model.SpeciesCandidate)
	roots := make([]model.SpeciesCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		groupKey := strings.TrimSpace(candidate.GroupKey)
		if parent := strings.TrimSpace(candidate.ParentKey); parent != "" && groupKey != "" {
			hasHierarchy = true
			childrenByParent[parent] = append(childrenByParent[parent], candidate)
			continue
		}
		roots = append(roots, candidate)
		if candidate.HasChildren {
			hasHierarchy = true
		}
	}
	if !hasHierarchy || len(roots) == 0 {
		return model.SpeciesCandidate{}, false, nil
	}

	sortFamilyCandidatesForHierarchy(roots)
	for key := range childrenByParent {
		sortFamilyCandidatesForHierarchy(childrenByParent[key])
	}

	current := roots
	stack := make([][]model.SpeciesCandidate, 0, 4)
	levelTitle := "top-level"
	for {
		choices, choiceByValue := familyChoicesFromCandidates(current)
		result, err := tui.RunSearchPage(tui.SearchPage{
			Path:        p.tuiPath("Startup", "TAIR family search", levelTitle),
			Title:       p.t("TAIR family search"),
			Description: p.t("Browse TAIR families one hierarchy level at a time. Choose a [group] entry to open subfamilies, or choose a leaf family to continue."),
			Label:       p.t("Keyword"),
			Choices:     choices,
			AllowBack:   true,
			AllowHome:   p.allowHome(true),
			Hints: []string{
				p.t("This page shows only one level of the family tree."),
				p.t("Entries marked [group] open the next level; leaf entries go directly to the TAIR results table."),
			},
			Filter: func(query string, _ []tui.Choice) []tui.Choice {
				query = strings.TrimSpace(query)
				if query == "" {
					filteredChoices, _ := familyChoicesFromCandidates(current)
					return filteredChoices
				}
				filtered := searchFn(query, current)
				sortFamilyCandidatesForHierarchy(filtered)
				filteredChoices, _ := familyChoicesFromCandidates(filtered)
				return filteredChoices
			},
		})
		if err != nil {
			return model.SpeciesCandidate{}, true, err
		}
		if result.Nav == tui.NavHome {
			return model.SpeciesCandidate{}, true, ErrBackToDatabaseSelection
		}
		if result.Nav == tui.NavExit {
			return model.SpeciesCandidate{}, true, ErrExitRequested
		}
		if result.Nav == tui.NavBack {
			if len(stack) == 0 {
				return model.SpeciesCandidate{}, true, ErrBackToDatabaseSelection
			}
			current = stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			levelTitle = "subfamilies"
			continue
		}
		selected, ok := choiceByValue[result.Value]
		if !ok {
			return model.SpeciesCandidate{}, true, ErrExitRequested
		}
		children := childrenByParent[strings.TrimSpace(selected.GroupKey)]
		if len(children) > 0 {
			stack = append(stack, current)
			current = children
			levelTitle = strings.TrimSpace(selected.GenomeLabel)
			continue
		}
		return selected, true, nil
	}
}

func familyCandidateStableKey(candidate model.SpeciesCandidate) string {
	return strings.ToLower(strings.TrimSpace(strings.Join([]string{
		firstNonEmptyText(candidate.GroupKey, candidate.JBrowseName),
		strings.TrimSpace(candidate.ParentKey),
		strings.TrimSpace(candidate.GenomeLabel),
	}, "|")))
}

func familyChoicesFromCandidates(candidates []model.SpeciesCandidate) ([]tui.Choice, map[string]model.SpeciesCandidate) {
	choices := make([]tui.Choice, 0, len(candidates))
	choiceByValue := make(map[string]model.SpeciesCandidate, len(candidates))
	for _, candidate := range candidates {
		value := strings.TrimSpace(candidate.GroupKey)
		if value == "" {
			value = strings.TrimSpace(candidate.JBrowseName)
		}
		label := strings.TrimSpace(candidate.GenomeLabel)
		if label == "" {
			label = strings.TrimSpace(candidate.JBrowseName)
		}
		if candidate.HasChildren {
			label += " [group]"
		}
		description := strings.TrimSpace(candidate.CommonName)
		if fullName := strings.TrimSpace(candidate.JBrowseName); fullName != "" && !strings.EqualFold(fullName, label) {
			if description != "" {
				description = fullName + " | " + description
			} else {
				description = fullName
			}
		}
		choices = append(choices, tui.Choice{
			Value:       value,
			Label:       label,
			Description: description,
		})
		choiceByValue[value] = candidate
	}
	return choices, choiceByValue
}

func sortFamilyCandidatesForHierarchy(candidates []model.SpeciesCandidate) {
	sort.SliceStable(candidates, func(i, j int) bool {
		left := candidates[i]
		right := candidates[j]
		if left.HasChildren != right.HasChildren {
			return left.HasChildren
		}
		leftLabel := strings.ToLower(strings.TrimSpace(firstNonEmptyText(left.GenomeLabel, left.JBrowseName)))
		rightLabel := strings.ToLower(strings.TrimSpace(firstNonEmptyText(right.GenomeLabel, right.JBrowseName)))
		if leftLabel != rightLabel {
			return leftLabel < rightLabel
		}
		leftCount := parseFamilyGeneCount(left.CommonName)
		rightCount := parseFamilyGeneCount(right.CommonName)
		if leftCount != rightCount {
			return leftCount < rightCount
		}
		return strings.ToLower(strings.TrimSpace(left.JBrowseName)) < strings.ToLower(strings.TrimSpace(right.JBrowseName))
	})
}

func familyFuzzyScore(candidate model.SpeciesCandidate, query string) float64 {
	query = strings.TrimSpace(query)
	if query == "" {
		return 0
	}
	queryLower := strings.ToLower(query)
	queryLoose := normalizeFamilySearchText(query)
	if queryLoose == "" {
		queryLoose = queryLower
	}
	fields := []string{
		candidate.GenomeLabel,
		candidate.JBrowseName,
		candidate.CommonName,
		candidate.SearchAlias,
		candidate.GroupKey,
		candidate.ParentKey,
		candidate.LabelName,
	}
	score := 0.0
	for index, field := range fields {
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}
		fieldLower := strings.ToLower(field)
		fieldLoose := normalizeFamilySearchText(field)
		weight := math.Max(1, 7-float64(index))
		switch {
		case fieldLower == queryLower:
			score += 200 * weight
		case fieldLoose == queryLoose:
			score += 170 * weight
		case strings.HasPrefix(fieldLower, queryLower):
			score += 120 * weight
		case strings.HasPrefix(fieldLoose, queryLoose):
			score += 100 * weight
		case strings.Contains(fieldLower, queryLower):
			score += 70 * weight
		case strings.Contains(fieldLoose, queryLoose):
			score += 55 * weight
		default:
			score += familySubsequenceScore(fieldLoose, queryLoose) * weight
		}
	}
	score -= float64(len(strings.Fields(strings.ToLower(firstNonEmptyText(candidate.JBrowseName, candidate.GenomeLabel)))))
	return score
}

func familySubsequenceScore(text string, query string) float64 {
	text = strings.TrimSpace(text)
	query = strings.TrimSpace(query)
	if text == "" || query == "" {
		return 0
	}
	textRunes := []rune(text)
	queryRunes := []rune(query)
	pos := 0
	spanStart := -1
	spanEnd := -1
	matched := 0
	for _, q := range queryRunes {
		found := false
		for pos < len(textRunes) {
			if textRunes[pos] == q {
				if spanStart < 0 {
					spanStart = pos
				}
				spanEnd = pos
				matched++
				pos++
				found = true
				break
			}
			pos++
		}
		if !found {
			break
		}
	}
	if matched == 0 {
		return 0
	}
	score := float64(matched * 8)
	if matched == len(queryRunes) {
		score += 25
	}
	if spanStart == 0 {
		score += 12
	}
	if spanStart >= 0 && spanEnd >= spanStart {
		span := spanEnd - spanStart + 1
		score += math.Max(0, 12-float64(span-len(queryRunes)))
	}
	return score
}

func normalizeFamilySearchText(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var b strings.Builder
	b.Grow(len(value))
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func parseFamilyGeneCount(value string) int {
	fields := strings.Fields(strings.TrimSpace(value))
	if len(fields) == 0 {
		return 0
	}
	count, err := strconv.Atoi(fields[0])
	if err != nil {
		return 0
	}
	return count
}

func (p *Prompter) SequenceInput() (string, error) {
	result, err := tui.RunMultiLinePage(tui.MultiLinePage{
		Path:          p.blastTUIPath("BLAST input"),
		Title:         p.t("BLAST input"),
		Description:   p.t("Paste one or more BLAST queries, one per line, or paste a FASTA entry / Phytozome gene or transcript report URL.") + "\n" + p.t("You can also type load \"file.fasta\" to read from the program directory."),
		AllowEmpty:    true,
		AllowBack:     true,
		AllowHome:     p.allowHome(true),
		ConfirmText:   tui.ButtonRunBLAST,
		AllowOpenFile: true,
		OpenFileTitle: "Open BLAST input file",
		Hints:         []string{p.t("Finish sequence input with an empty line.")},
	})
	if err != nil {
		return "", err
	}
	if navErr := tuiNavError(result.Nav, ErrBackToSpeciesSelection); navErr != nil {
		return "", navErr
	}
	return result.Text, nil

}

func targetIDLabel(targetID int) string {
	if targetID == 0 {
		return ""
	}
	return fmt.Sprintf(" (target id %d)", targetID)
}

type KeywordInputResult struct {
	Text       string
	WideSearch bool
}

func (p *Prompter) KeywordInput() (KeywordInputResult, error) {
	secondaryText := ""
	secondaryShortcut := ""
	secondaryAction := ""
	if p.keywordWideSearchContext() {
		secondaryText = tui.ButtonWideSearch
		secondaryShortcut = tui.ShortcutWideSearch
		secondaryAction = "wide_search"
	}
	result, err := tui.RunMultiLinePage(tui.MultiLinePage{
		Path:              p.tuiPath("Startup", "Species", "Keyword input"),
		Title:             p.t("Keyword input"),
		Description:       p.t("Paste one or more keywords for the selected species.") + "\n" + p.t("Separate them by spaces or new lines, then finish with an empty line."),
		AllowEmpty:        true,
		AllowBack:         true,
		AllowHome:         p.allowHome(true),
		ConfirmText:       tui.ButtonSearch,
		SecondaryText:     secondaryText,
		SecondaryShortcut: secondaryShortcut,
		SecondaryAction:   secondaryAction,
	})
	if err != nil {
		return KeywordInputResult{}, err
	}
	if navErr := tuiNavError(result.Nav, ErrBackToSpeciesSelection); navErr != nil {
		return KeywordInputResult{}, navErr
	}
	return KeywordInputResult{
		Text:       result.Text,
		WideSearch: result.Action == "wide_search",
	}, nil

}

func (p *Prompter) OpenSessionInput() (string, error) {
	result, err := tui.RunMultiLinePage(tui.MultiLinePage{
		Path:           p.tuiPath("Startup", "Explore", "Open session"),
		Title:          p.t("Open session"),
		Description:    p.t("Enter a .pgo file path. Absolute paths are opened directly; a plain file name is opened from output, with or without .pgo."),
		AllowEmpty:     false,
		RawInput:       true,
		ConfirmOnEnter: true,
		AllowBack:      true,
		AllowHome:      p.allowHome(true),
		ConfirmText:    tui.ButtonOpen,
		AllowOpenFile:  true,
		OpenFileTitle:  "Open session snapshot",
	})
	if err != nil {
		return "", err
	}
	if navErr := tuiNavError(result.Nav, ErrBackToDatabaseSelection); navErr != nil {
		return "", navErr
	}
	return strings.TrimSpace(result.Text), nil
}

func (p *Prompter) CanvasAddItemInput() (string, string, []string, error) {
	result, err := tui.RunMultiLinePage(tui.MultiLinePage{
		Path:           p.tuiPath("Startup", "Explore", "Canvas", "Add canvas"),
		Title:          "Add canvas",
		Description:    "Paste FASTA / phgo FASTA text, drop one FASTA file, or enter one .pgo session snapshot to create new canvas item(s).",
		AllowEmpty:     false,
		ConfirmOnEnter: false,
		AllowBack:      true,
		AllowHome:      p.allowHome(true),
		ConfirmText:    tui.ButtonApply,
		AllowOpenFile:  true,
		AllowOpenFiles: true,
		OpenFileTitle:  "Open FASTA or session snapshot",
	})
	if err != nil {
		return "", "", nil, err
	}
	if navErr := tuiNavError(result.Nav, ErrBackToRowSelection); navErr != nil {
		return "", "", nil, navErr
	}
	return strings.TrimSpace(result.Text), strings.TrimSpace(result.SourcePath), append([]string(nil), result.SourcePaths...), nil
}

func (p *Prompter) CanvasMultiFileMode(fileCount int) (string, error) {
	result, err := tui.RunChoiceModalPage(tui.ChoiceModalPage{
		Path:    p.tuiPath("Startup", "Explore", "Canvas", "Add canvas", "Multiple files"),
		Title:   "Add multiple files",
		Message: fmt.Sprintf("%d text/FASTA files were selected. Choose how to add them.", fileCount),
		Choices: []tui.Choice{
			{Value: "one", Label: "One canvas", Description: "Merge all selected files into one canvas; use the first file's first line as its name."},
			{Value: "many", Label: "Multiple canvases", Description: "Create one canvas for each selected file."},
		},
		ConfirmText: tui.ButtonSelect,
		AllowClose:  true,
	})
	if err != nil {
		return "", err
	}
	if result.Value == "close" || result.Value == "" {
		return "", ErrBackToRowSelection
	}
	return result.Value, nil
}

func (p *Prompter) CanvasAddRowsInput() (string, error) {
	result, err := tui.RunMultiLinePage(tui.MultiLinePage{
		Path:           p.tuiPath("Startup", "Explore", "Canvas", "Add rows"),
		Title:          "Add rows",
		Description:    "Paste FASTA / phgo FASTA text to append rows to the current canvas table. Session snapshots (.pgo) can only be added from Add canvas.",
		AllowEmpty:     false,
		ConfirmOnEnter: false,
		AllowBack:      true,
		AllowHome:      p.allowHome(true),
		ConfirmText:    tui.ButtonApply,
		AllowOpenFile:  true,
		OpenFileTitle:  "Open FASTA file",
	})
	if err != nil {
		return "", err
	}
	if navErr := tuiNavError(result.Nav, ErrBackToRowSelection); navErr != nil {
		return "", navErr
	}
	return strings.TrimSpace(result.Text), nil
}

func (p *Prompter) CanvasRenameInput(initial string) (string, error) {
	result, err := tui.RunSmallTextInputModal(tui.SmallTextInputModalPage{
		Path:        p.tuiPath("Startup", "Explore", "Canvas", "Rename canvas"),
		Title:       "Rename canvas",
		Label:       "name",
		Initial:     strings.TrimSpace(initial),
		ConfirmText: "Rename",
	})
	if err != nil {
		return "", err
	}
	if navErr := tuiNavError(result.Nav, ErrBackToRowSelection); navErr != nil {
		return "", navErr
	}
	return strings.TrimSpace(result.Text), nil
}

func (p *Prompter) CanvasSaveSettings(defaultBaseName string, backTarget error) (CanvasSaveSettings, error) {
	defaults := p.lastExportSettings
	if strings.TrimSpace(defaults.FastaHeaderMode.String()) == "" {
		defaults.FastaHeaderMode = model.FastaHeaderModePhgo
		defaults.UsePhgoHeader = true
	}
	if !defaults.WriteText && !defaults.WriteSession {
		defaults.WriteText = true
		defaults.WriteSession = true
	}
	result, err := tui.RunExportSettingsModal(tui.ExportSettingsPage{
		Path:                p.tuiPath("Startup", "Explore", "Canvas", "Save snapshot"),
		Title:               "Canvas export settings",
		Message:             p.t("FASTA exports all selected canvas rows into one file in canvas order. Snapshot saves the whole canvas workspace as .pgo."),
		FileLabel:           "File name",
		FileInitial:         strings.TrimSpace(defaultBaseName),
		SessionLabel:        p.t("Save canvas snapshot (.pgo)"),
		SessionInitial:      defaults.WriteSession,
		ShowReport:          false,
		ShowSession:         true,
		WriteText:           true,
		WriteExcel:          false,
		WriteRawExcel:       false,
		ShowWriteText:       true,
		ShowAllRowsFasta:    true,
		ShowWriteExcel:      false,
		ShowWriteRawExcel:   false,
		ShowFastaHeaderMode: true,
		FastaHeaderMode:     string(model.NormalizeFastaHeaderMode(defaults.FastaHeaderMode, defaults.UsePhgoHeader)),
		UsePhgoHeader:       model.NormalizeFastaHeaderMode(defaults.FastaHeaderMode, defaults.UsePhgoHeader) == model.FastaHeaderModePhgo,
		AllowBack:           true,
		AllowHome:           p.allowHome(true),
		ConfirmText:         tui.ButtonExport,
	})
	if err != nil {
		return CanvasSaveSettings{}, err
	}
	if navErr := tuiNavError(result.Nav, backTarget); navErr != nil {
		return CanvasSaveSettings{}, navErr
	}
	settings := CanvasSaveSettings{
		BaseName:            sanitizeFileName(result.FileName),
		WriteSession:        result.WriteSession,
		WriteText:           result.WriteText,
		WriteConvertedFasta: false,
		WriteAllRows:        result.WriteAllRows,
		FastaHeaderMode:     model.NormalizeFastaHeaderMode(model.FastaHeaderMode(result.FastaHeaderMode), result.UsePhgoHeader),
		UsePhgoHeader:       result.UsePhgoHeader,
	}
	p.lastExportSettings.BaseName = settings.BaseName
	p.lastExportSettings.WriteSession = settings.WriteSession
	p.lastExportSettings.WriteText = settings.WriteText
	p.lastExportSettings.WriteConvertedFasta = false
	p.lastExportSettings.WriteAllRows = settings.WriteAllRows
	p.lastExportSettings.WriteExcel = false
	p.lastExportSettings.WriteRawExcel = false
	p.lastExportSettings.FastaHeaderMode = settings.FastaHeaderMode
	p.lastExportSettings.UsePhgoHeader = settings.UsePhgoHeader
	return settings, nil
}

func (p *Prompter) keywordWideSearchContext() bool {
	for _, part := range p.sessionPath {
		part = strings.ToLower(strings.TrimSpace(part))
		if part == "phytozome" || part == "lemna" {
			return true
		}
	}
	return false
}

func (p *Prompter) phytozomeContext() bool {
	for _, part := range p.sessionPath {
		part = strings.ToLower(strings.TrimSpace(part))
		if part == "phytozome" {
			return true
		}
	}
	return false
}

func (p *Prompter) familyContext() bool {
	for _, part := range p.sessionPath {
		part = strings.ToLower(strings.TrimSpace(part))
		if part == "family" || strings.Contains(part, "tair family") {
			return true
		}
	}
	return false
}

func (p *Prompter) keywordRowSelectionDescription() string {
	if p.familyContext() {
		return p.t("No rows are selected by default in TAIR family mode. Review the family result table and choose exactly the rows you want.")
	}
	return p.t("The first result under each search term is selected by default.")
}

func (p *Prompter) SelectKeywordRows(groups []model.KeywordSearchGroup) (KeywordRowSelection, error) {
	return p.selectKeywordRows(groups, nil)
}

func (p *Prompter) SelectKeywordRowsWithInitial(groups []model.KeywordSearchGroup, initial []bool) (KeywordRowSelection, error) {
	return p.selectKeywordRows(groups, initial)
}

func (p *Prompter) selectKeywordRows(groups []model.KeywordSearchGroup, initial []bool) (KeywordRowSelection, error) {
	totalRows := countKeywordResultRows(groups)
	selected := make([]bool, totalRows)
	flatRows := make([]model.KeywordResultRow, 0, totalRows)
	type flatRowRef struct {
		group int
		row   int
	}
	flatRefs := make([]flatRowRef, 0, totalRows)
	offset := 0
	for groupIndex, group := range groups {
		if len(group.Rows) > 0 {
			selected[offset] = true
		}
		for rowIndex, row := range group.Rows {
			flatRows = append(flatRows, row)
			flatRefs = append(flatRefs, flatRowRef{group: groupIndex, row: rowIndex})
		}
		offset += len(group.Rows)
	}
	groupLabels := make([]string, 0, len(groups))
	for _, group := range groups {
		if label := strings.TrimSpace(group.SearchTerm); label != "" {
			groupLabels = append(groupLabels, label)
		}
	}
	prepared, err := prepareResultTableValue(tui.TaskPage{
		Path:        p.tuiPath("Startup", "Species", "Keyword input", "Keyword results", "Loading"),
		Title:       "Loading keyword results",
		Description: "Preparing the keyword result table.",
		Initial:     "Loading keyword results...",
	}, p.consumeKeywordResultTableCue(), notifyaudio.PlayKeywordResult, func(update func(string)) (struct {
		columns   []tui.TableColumn
		tableRows []tui.TableRow
	}, error) {
		taskUpdate := promptTaskUpdate(update)
		taskUpdate("Preparing keyword result rows...")
		columns, tableRows := buildKeywordSelectionTable(flatRows)
		taskUpdate("Keyword result table is ready.")
		return struct {
			columns   []tui.TableColumn
			tableRows []tui.TableRow
		}{
			columns:   columns,
			tableRows: tableRows,
		}, nil
	})
	if err != nil {
		return KeywordRowSelection{}, err
	}
	columns := prepared.columns
	tableRows := prepared.tableRows
	stateKey := tableStateKey("keyword", columns, tableRows)
	if cached, ok := p.keywordSelections[stateKey]; ok && len(cached) == totalRows {
		selected = append([]bool(nil), cached...)
	} else if len(initial) == totalRows {
		selected = append([]bool(nil), initial...)
	} else if !p.familyContext() {
		offset := 0
		for _, group := range groups {
			if len(group.Rows) > 0 {
				selected[offset] = true
			}
			offset += len(group.Rows)
		}
	}
	for {
		result, err := tui.RunRowSelectionPage(tui.RowSelectionPage{
			Path:          p.tuiPath("Startup", "Species", "Keyword input", "Keyword results", "Row selection"),
			Title:         p.t("Keyword results:"),
			Description:   p.keywordRowSelectionDescription(),
			Columns:       columns,
			Rows:          tableRows,
			Selected:      selected,
			Sort:          tui.TableSort{Column: -1, Direction: tui.SortAscending},
			GroupSort:     true,
			GroupLabels:   groupLabels,
			AllowBack:     true,
			AllowHome:     p.allowHome(true),
			ConfirmText:   tui.ButtonView,
			GenerateText:  tui.ButtonExport,
			ExtraText:     tui.ButtonRunBLAST,
			ExtraShortcut: tui.ShortcutBlast,
			ExtraAction:   "blast",
			ExtraActions: []tui.Action{
				{Value: "canvas", Label: "Create canvas", Shortcut: "F3", Primary: true},
			},
			State:         p.rowStates[stateKey],
			AliasColumnID: "label_name",
			LoadAliases: func(rowIndex int) tui.RowAliasChoices {
				if rowIndex < 0 || rowIndex >= len(flatRows) {
					return tui.RowAliasChoices{}
				}
				return keywordRowAliasChoices(flatRows[rowIndex])
			},
			ApplyAlias: func(rowIndex int, alias string) (tui.TableRow, error) {
				alias = strings.TrimSpace(alias)
				if alias == "" {
					return tui.TableRow{}, fmt.Errorf("alias labelname cannot be empty")
				}
				if rowIndex < 0 || rowIndex >= len(flatRows) || rowIndex >= len(flatRefs) {
					return tui.TableRow{}, fmt.Errorf("no keyword row is selected")
				}
				oldLabel := strings.TrimSpace(flatRows[rowIndex].LabelName)
				row := keywordRowWithSelectedAlias(flatRows[rowIndex], alias)
				flatRows[rowIndex] = row
				ref := flatRefs[rowIndex]
				if ref.group >= 0 && ref.group < len(groups) && ref.row >= 0 && ref.row < len(groups[ref.group].Rows) {
					groups[ref.group].Rows[ref.row] = row
					if strings.TrimSpace(groups[ref.group].LabelName) == "" || strings.EqualFold(strings.TrimSpace(groups[ref.group].LabelName), oldLabel) || len(groups[ref.group].Rows) == 1 {
						groups[ref.group].LabelName = alias
						groups[ref.group].LabelSourceField = "user selected alias"
						groups[ref.group].LabelSourceValue = alias
						groups[ref.group].LabelMethod = "manual alias selection"
					}
				}
				_, refreshedRows := buildKeywordSelectionTable(flatRows)
				if rowIndex >= len(refreshedRows) {
					return tui.TableRow{}, fmt.Errorf("updated keyword row is unavailable")
				}
				tableRows[rowIndex] = refreshedRows[rowIndex]
				return tableRows[rowIndex], nil
			},
			LoadDetail: func(ctx context.Context, rowIndex int, pageIndex int, itemIndex int) (tui.DetailItem, bool, error) {
				p.detailLoadMu.Lock()
				defer p.detailLoadMu.Unlock()
				if rowIndex < 0 || rowIndex >= len(flatRows) {
					return tui.DetailItem{}, false, nil
				}
				row := flatRows[rowIndex]
				if !detailPageIsFASTA(pageIndex, itemIndex, len(keywordRowDetailPages(row))) {
					return tui.DetailItem{}, false, nil
				}
				cacheKey := keywordDetailFASTACacheKey(row)
				if cached := strings.TrimSpace(p.detailFASTACache[cacheKey]); cached != "" {
					return detailFASTALoadedItem(cached), true, nil
				}
				if p.loadKeywordFASTA == nil {
					return tui.DetailItem{
						Label:       "FASTA",
						Value:       "Sequence loading is unavailable in this context.",
						ActionLabel: "Click here",
						ActionHint:  "or press Enter to retry",
						ActionKey:   "Enter",
					}, true, nil
				}
				sequence, err := p.loadKeywordFASTA(ctx, row)
				if err != nil {
					return detailFASTAUnavailableItem(err), true, nil
				}
				p.detailFASTACache[cacheKey] = strings.TrimSpace(sequence)
				return detailFASTALoadedItem(sequence), true, nil
			},
		})
		if err != nil {
			return KeywordRowSelection{}, err
		}
		p.rowStates[stateKey] = result.State
		if navErr := tuiNavError(result.Nav, ErrBackToQueryInput); navErr != nil {
			p.keywordSelections[stateKey] = append([]bool(nil), result.Selected...)
			return KeywordRowSelection{}, navErr
		}
		selected = result.Selected
		p.keywordSelections[stateKey] = append([]bool(nil), selected...)
		if result.FilterRequested {
			if err := p.UniversalFilter(p.tuiPath("Startup", "Species", "Keyword input", "Keyword results", "New Universal Filter")); err != nil {
				return KeywordRowSelection{}, err
			}
			continue
		}
		chosen := make([]model.KeywordResultRow, 0, totalRows)
		for i, ok := range selected {
			if ok {
				chosen = append(chosen, flatRows[i])
			}
		}
		selectedByGroup := make([][]bool, len(groups))
		for groupIndex, group := range groups {
			selectedByGroup[groupIndex] = make([]bool, len(group.Rows))
		}
		for i, ok := range selected {
			if i < len(flatRefs) {
				ref := flatRefs[i]
				if ref.group >= 0 && ref.group < len(selectedByGroup) && ref.row >= 0 && ref.row < len(selectedByGroup[ref.group]) {
					selectedByGroup[ref.group][ref.row] = ok
				}
			}
		}
		if result.Action == "blast" {
			if result.ActionRow >= 0 && result.ActionRow < len(flatRows) {
				return KeywordRowSelection{Rows: []model.KeywordResultRow{flatRows[result.ActionRow]}, Selected: append([]bool(nil), selected...), SelectedByGroup: selectedByGroup, RunBlast: true}, nil
			}
			return KeywordRowSelection{Rows: chosen, Selected: append([]bool(nil), selected...), SelectedByGroup: selectedByGroup, RunBlast: true}, nil
		}
		if result.Action == "canvas" {
			if result.ActionRow >= 0 && result.ActionRow < len(flatRows) {
				singleSelectedByGroup := make([][]bool, len(groups))
				for groupIndex, group := range groups {
					singleSelectedByGroup[groupIndex] = make([]bool, len(group.Rows))
				}
				ref := flatRefs[result.ActionRow]
				if ref.group >= 0 && ref.group < len(singleSelectedByGroup) && ref.row >= 0 && ref.row < len(singleSelectedByGroup[ref.group]) {
					singleSelectedByGroup[ref.group][ref.row] = true
				}
				return KeywordRowSelection{Rows: []model.KeywordResultRow{flatRows[result.ActionRow]}, Selected: append([]bool(nil), selected...), SelectedByGroup: singleSelectedByGroup, CreateCanvas: true}, nil
			}
			return KeywordRowSelection{Rows: chosen, Selected: append([]bool(nil), selected...), SelectedByGroup: selectedByGroup, CreateCanvas: true}, nil
		}
		if len(chosen) == 0 {
			return KeywordRowSelection{}, fmt.Errorf("no rows selected")
		}
		if result.GenerateFile {
			return KeywordRowSelection{Rows: chosen, Selected: append([]bool(nil), selected...), SelectedByGroup: selectedByGroup, GenerateFile: true}, nil
		}
	}

}

func (p *Prompter) SelectBlastRows(rows []model.BlastResultRow) ([]model.BlastResultRow, error) {
	selection, err := p.selectBlastRows(rows, false, blastRowsBackTarget())
	return selection.Rows, err
}

func (p *Prompter) SelectBlastRowsBatch(rows []model.BlastResultRow) (BlastRowSelection, error) {
	return p.selectBlastRows(rows, true, blastRowsBackTarget())
}

func (p *Prompter) SelectBlastRowsBatchWithBack(rows []model.BlastResultRow, backTarget error) (BlastRowSelection, error) {
	return p.selectBlastRows(rows, true, backTarget)
}

func (p *Prompter) SelectBlastRowsWithOptions(rows []model.BlastResultRow, backTarget error, allowDoneAll bool) (BlastRowSelection, error) {
	return p.selectBlastRows(rows, allowDoneAll, backTarget)
}

func (p *Prompter) SelectBlastRowsWithInitial(rows []model.BlastResultRow, backTarget error, allowDoneAll bool, initial []bool, initialFilterFlags []bool) (BlastRowSelection, error) {
	return p.selectBlastRowsWithInitial(rows, allowDoneAll, backTarget, initial, initialFilterFlags)
}

func (p *Prompter) SelectBlastRuns(runs []BlastRunView, backTarget error) (BlastRowSelection, error) {
	return p.SelectBlastRunsWithOptions(runs, backTarget, BlastRunSelectionOptions{})
}

func (p *Prompter) SelectBlastRunsWithOptions(runs []BlastRunView, backTarget error, options BlastRunSelectionOptions) (BlastRowSelection, error) {
	return p.selectBlastRunsWithState(runs, backTarget, options, nil, nil)
}

func (p *Prompter) SelectBlastRunsWithInitial(runs []BlastRunView, backTarget error, initial [][]bool, initialFilterFlags [][]bool) (BlastRowSelection, error) {
	return p.selectBlastRunsWithState(runs, backTarget, BlastRunSelectionOptions{}, initial, initialFilterFlags)
}

func (p *Prompter) selectBlastRunsWithState(runs []BlastRunView, backTarget error, options BlastRunSelectionOptions, initial [][]bool, initialFilterFlags [][]bool) (BlastRowSelection, error) {
	prepared, err := prepareResultTableValue(tui.TaskPage{
		Path:        p.blastTUIPath("BLAST input", "BLAST results", "Loading"),
		Title:       "Loading BLAST results",
		Description: "Preparing the BLAST result tables.",
		Initial:     "Loading BLAST results...",
	}, p.consumeBlastResultTableCue(), notifyaudio.PlayBlastResult, func(update func(string)) (struct {
		items         []tui.BlastRunItem
		tableKeyParts []string
	}, error) {
		taskUpdate := promptTaskUpdate(update)
		items := make([]tui.BlastRunItem, 0, len(runs))
		tableKeyParts := make([]string, 0, len(runs))
		for i, run := range runs {
			taskUpdate(fmt.Sprintf("Preparing BLAST result table %d/%d...", i+1, len(runs)))
			columns, tableRows := buildBlastSelectionTable(run.Rows)
			selected := make([]bool, len(run.Rows))
			for r := range selected {
				selected[r] = true
			}
			tableKeyParts = append(tableKeyParts, tableStateKey(fmt.Sprintf("blast-run-%d", i), columns, tableRows))
			items = append(items, tui.BlastRunItem{
				Label:       blastRunGeneLabel(i, run.Item),
				AltLabel:    blastRunLabelName(i, run.Item),
				Description: fmt.Sprintf("%d/%d lines", len(run.Rows), len(run.Rows)),
				Columns:     columns,
				Rows:        tableRows,
				Selected:    selected,
			})
		}
		taskUpdate("BLAST result tables are ready.")
		return struct {
			items         []tui.BlastRunItem
			tableKeyParts []string
		}{
			items:         items,
			tableKeyParts: tableKeyParts,
		}, nil
	})
	if err != nil {
		return BlastRowSelection{}, err
	}
	items := prepared.items
	tableKeyParts := prepared.tableKeyParts
	stateKey := "blast-runs:" + digestStrings(tableKeyParts)
	if cached, ok := p.blastRunSelected[stateKey]; ok && len(cached) == len(items) {
		for i := range items {
			if len(cached[i]) == len(items[i].Rows) {
				items[i].Selected = append([]bool(nil), cached[i]...)
			}
		}
	} else if len(initial) == len(items) {
		for i := range items {
			if len(initial[i]) == len(items[i].Rows) {
				items[i].Selected = append([]bool(nil), initial[i]...)
			}
		}
	}
	if cachedFlags, ok := p.blastRunFilterFlags[stateKey]; ok && len(cachedFlags) == len(items) {
		for i := range items {
			if len(cachedFlags[i]) == len(items[i].Rows) {
				items[i].FilterFlags = append([]bool(nil), cachedFlags[i]...)
			}
		}
	} else if len(initialFilterFlags) == len(items) {
		for i := range items {
			if len(initialFilterFlags[i]) == len(items[i].Rows) {
				items[i].FilterFlags = append([]bool(nil), initialFilterFlags[i]...)
			}
		}
	}
	filterSettings := p.blastFilterSettings
	filterApplied := anyPromptFilterFlagsByRun(items)
	filterCleared := false
	for {
		result, err := tui.RunBlastRunSelectionPage(tui.BlastRunSelectionPage{
			Path:             p.blastTUIPath("BLAST input", "BLAST results", "Row selection"),
			Title:            "BLAST row selection",
			Description:      "Choose a BLAST query on the left and review its result rows on the right.",
			Items:            items,
			ForceExportScope: options.OriginalRunCount > 1,
			AllowFilter:      blastRunsHaveAllExternalReferences(runs),
			FilterText:       tui.ButtonFilter,
			AllowBack:        true,
			AllowHome:        p.allowHome(true),
			ConfirmText:      tui.ButtonView,
			GenerateText:     tui.ButtonExport,
			DetailAction:     "blast",
			ExtraActions: []tui.Action{
				{Value: "canvas", Label: "Create canvas", Shortcut: "F3", Primary: true},
			},
			State:         p.blastRunStates[stateKey],
			AliasColumnID: "label_name",
			LoadAliases: func(runIndex int, rowIndex int) tui.RowAliasChoices {
				if runIndex < 0 || runIndex >= len(runs) || rowIndex < 0 || rowIndex >= len(runs[runIndex].Rows) {
					return tui.RowAliasChoices{}
				}
				return blastRowAliasChoices(runs[runIndex].Rows[rowIndex])
			},
			ApplyAlias: func(runIndex int, rowIndex int, alias string) (tui.TableRow, error) {
				alias = strings.TrimSpace(alias)
				if alias == "" {
					return tui.TableRow{}, fmt.Errorf("alias labelname cannot be empty")
				}
				if runIndex < 0 || runIndex >= len(runs) || runIndex >= len(items) || rowIndex < 0 || rowIndex >= len(runs[runIndex].Rows) || rowIndex >= len(items[runIndex].Rows) {
					return tui.TableRow{}, fmt.Errorf("no BLAST row is selected")
				}
				row := blastRowWithSelectedAlias(runs[runIndex].Rows[rowIndex], alias)
				runs[runIndex].Rows[rowIndex] = row
				_, refreshedRows := buildBlastSelectionTable(runs[runIndex].Rows)
				if rowIndex >= len(refreshedRows) {
					return tui.TableRow{}, fmt.Errorf("updated BLAST row is unavailable")
				}
				items[runIndex].Rows[rowIndex] = refreshedRows[rowIndex]
				return items[runIndex].Rows[rowIndex], nil
			},
			LoadDetail: func(ctx context.Context, runIndex int, rowIndex int, pageIndex int, itemIndex int) (tui.DetailItem, bool, error) {
				p.detailLoadMu.Lock()
				defer p.detailLoadMu.Unlock()
				if runIndex < 0 || runIndex >= len(runs) || rowIndex < 0 || rowIndex >= len(runs[runIndex].Rows) {
					return tui.DetailItem{}, false, nil
				}
				if !detailPageIsFASTA(pageIndex, itemIndex, len(blastRowDetailPages(runs[runIndex].Rows[rowIndex]))) {
					return tui.DetailItem{}, false, nil
				}
				row := runs[runIndex].Rows[rowIndex]
				cacheKey := blastDetailFASTACacheKey(row)
				if cached := strings.TrimSpace(p.detailFASTACache[cacheKey]); cached != "" {
					return detailFASTALoadedItem(cached), true, nil
				}
				if p.loadBlastFASTA == nil {
					return tui.DetailItem{
						Label:       "FASTA",
						Value:       "Sequence loading is unavailable in this context.",
						ActionLabel: "Click here",
						ActionHint:  "or press Enter to retry",
						ActionKey:   "Enter",
					}, true, nil
				}
				sequence, err := p.loadBlastFASTA(ctx, row)
				if err != nil {
					return detailFASTAUnavailableItem(err), true, nil
				}
				p.detailFASTACache[cacheKey] = strings.TrimSpace(sequence)
				return detailFASTALoadedItem(sequence), true, nil
			},
		})
		if err != nil {
			return BlastRowSelection{}, err
		}
		p.blastRunStates[stateKey] = result.State
		p.blastRunSelected[stateKey] = cloneBoolMatrixPrompt(result.SelectedByRun)
		p.blastRunFilterFlags[stateKey] = cloneBoolMatrixPrompt(result.FilterFlagsByRun)
		if navErr := tuiNavError(result.Nav, backTarget); navErr != nil {
			return BlastRowSelection{}, navErr
		}
		if result.FilterRequested {
			if err := p.UniversalFilter(p.blastTUIPath("BLAST input", "BLAST results", "New Universal Filter")); err != nil {
				return BlastRowSelection{}, err
			}
			continue
		}
		if legacyBlastFilterRuntimeEnabled && result.FilterRequested {
			filterResult, settingsErr := p.BlastFilterSettings(ErrBackToRowSelection)
			if settingsErr != nil {
				if errors.Is(settingsErr, ErrBackToRowSelection) {
					continue
				}
				return BlastRowSelection{}, settingsErr
			}
			if filterResult.ClearFilter {
				filterSettings = filterResult.Settings
				filterApplied = false
				filterCleared = true
				rowCounts := make([]int, len(items))
				for i := range items {
					rowCounts[i] = len(items[i].Rows)
				}
				cleared, clearErr := p.clearBlastRunFiltersWithProgress(rowCounts)
				if clearErr != nil {
					if blastFilterTaskCancelled(clearErr) {
						continue
					}
					return BlastRowSelection{}, clearErr
				}
				for i := range items {
					if i < len(cleared.SelectedByRun) && len(cleared.SelectedByRun[i]) == len(items[i].Rows) {
						items[i].Selected = append([]bool(nil), cleared.SelectedByRun[i]...)
					}
					if i < len(cleared.FlagsByRun) && len(cleared.FlagsByRun[i]) == len(items[i].Rows) {
						items[i].FilterFlags = append([]bool(nil), cleared.FlagsByRun[i]...)
					}
				}
				p.blastRunSelected[stateKey] = cloneBoolMatrixPrompt(selectedByRunFromItems(items))
				p.blastRunFilterFlags[stateKey] = cloneBoolMatrixPrompt(filterFlagsByRunFromItems(items))
				result.SelectedByRun = selectedByRunFromItems(items)
				result.FilterFlagsByRun = filterFlagsByRunFromItems(items)
				result.Selected = append([]bool(nil), items[result.RunIndex].Selected...)
				continue
			}
			suggestion, suggestErr := p.blastFilterSuggestionWithProgress(BlastFilterRequest{
				RowsByRun:     blastRunRows(runs),
				SelectedByRun: result.SelectedByRun,
				Settings:      filterResult.Settings,
				CurrentRun:    result.RunIndex,
			})
			if suggestErr != nil {
				if blastFilterTaskCancelled(suggestErr) {
					continue
				}
				return BlastRowSelection{}, suggestErr
			}
			for i := range items {
				if i < len(suggestion.SelectedByRun) && len(suggestion.SelectedByRun[i]) == len(items[i].Rows) {
					items[i].Selected = append([]bool(nil), suggestion.SelectedByRun[i]...)
				}
				if i < len(suggestion.FlagsByRun) && len(suggestion.FlagsByRun[i]) == len(items[i].Rows) {
					items[i].FilterFlags = append([]bool(nil), suggestion.FlagsByRun[i]...)
				}
			}
			filterSettings = suggestion.Settings
			filterApplied = true
			filterCleared = false
			p.blastRunSelected[stateKey] = cloneBoolMatrixPrompt(suggestion.SelectedByRun)
			p.blastRunFilterFlags[stateKey] = cloneBoolMatrixPrompt(suggestion.FlagsByRun)
			continue
		}
		if result.Action == "blast" {
			if result.RunIndex >= 0 && result.RunIndex < len(runs) && result.ActionRow >= 0 && result.ActionRow < len(runs[result.RunIndex].Rows) {
				return BlastRowSelection{Rows: []model.BlastResultRow{runs[result.RunIndex].Rows[result.ActionRow]}, RunBlast: true, RunIndex: result.RunIndex}, nil
			}
			rows := make([]model.BlastResultRow, 0)
			for runIndex := range items {
				if runIndex >= len(runs) || runIndex >= len(result.SelectedByRun) {
					continue
				}
				for rowIndex, ok := range result.SelectedByRun[runIndex] {
					if ok && rowIndex >= 0 && rowIndex < len(runs[runIndex].Rows) {
						rows = append(rows, runs[runIndex].Rows[rowIndex])
					}
				}
			}
			return BlastRowSelection{Rows: rows, RunBlast: true, RunIndex: result.RunIndex}, nil
		}
		if result.Action == "canvas" {
			if result.RunIndex >= 0 && result.RunIndex < len(runs) && result.ActionRow >= 0 && result.ActionRow < len(runs[result.RunIndex].Rows) {
				selectedByRun := make([][]bool, len(runs))
				for runIndex, run := range runs {
					selectedByRun[runIndex] = make([]bool, len(run.Rows))
				}
				selectedByRun[result.RunIndex][result.ActionRow] = true
				return BlastRowSelection{Rows: []model.BlastResultRow{runs[result.RunIndex].Rows[result.ActionRow]}, CreateCanvas: true, RunIndex: result.RunIndex, SelectedByRun: selectedByRun}, nil
			}
			rows := make([]model.BlastResultRow, 0)
			for runIndex := range items {
				if runIndex >= len(runs) || runIndex >= len(result.SelectedByRun) {
					continue
				}
				for rowIndex, ok := range result.SelectedByRun[runIndex] {
					if ok && rowIndex >= 0 && rowIndex < len(runs[runIndex].Rows) {
						rows = append(rows, runs[runIndex].Rows[rowIndex])
					}
				}
			}
			return BlastRowSelection{Rows: rows, CreateCanvas: true, RunIndex: result.RunIndex, SelectedByRun: cloneBoolMatrixPrompt(result.SelectedByRun)}, nil
		}
		if result.RunIndex < 0 || result.RunIndex >= len(runs) {
			result.RunIndex = 0
		}
		rows := runs[result.RunIndex].Rows
		chosen := make([]model.BlastResultRow, 0, len(rows))
		chosenNumbers := make([]int, 0, len(rows))
		for i, ok := range result.Selected {
			if ok && i < len(rows) {
				chosen = append(chosen, rows[i])
				chosenNumbers = append(chosenNumbers, i+1)
			}
		}
		rowsByRun := make([][]model.BlastResultRow, len(runs))
		rowNumbersByRun := make([][]int, len(runs))
		for runIndex, selected := range result.SelectedByRun {
			if runIndex < 0 || runIndex >= len(runs) {
				continue
			}
			runRows := runs[runIndex].Rows
			for i, ok := range selected {
				if ok && i < len(runRows) {
					rowsByRun[runIndex] = append(rowsByRun[runIndex], runRows[i])
					rowNumbersByRun[runIndex] = append(rowNumbersByRun[runIndex], i+1)
				}
			}
		}
		filterFlags := []bool(nil)
		if result.RunIndex >= 0 && result.RunIndex < len(result.FilterFlagsByRun) {
			filterFlags = append([]bool(nil), result.FilterFlagsByRun[result.RunIndex]...)
		}
		return BlastRowSelection{
			Rows:             chosen,
			GenerateFile:     result.GenerateFile,
			DoneAll:          result.DoneAll,
			RunIndex:         result.RunIndex,
			Selected:         append([]bool(nil), result.Selected...),
			SelectedByRun:    cloneBoolMatrixPrompt(result.SelectedByRun),
			RowNumbers:       chosenNumbers,
			RowsByRun:        rowsByRun,
			RowNumbersByRun:  rowNumbersByRun,
			FilterFlags:      filterFlags,
			FilterFlagsByRun: cloneBoolMatrixPrompt(result.FilterFlagsByRun),
			FilterSettings:   filterSettings,
			FilterApplied:    filterApplied,
			FilterCleared:    filterCleared,
		}, nil
	}
}

func blastRunGeneLabel(index int, item BlastQueryItemView) string {
	for _, value := range []string{item.ProteinID, item.TranscriptID, item.GeneID, item.RawInput, item.LabelName} {
		value = strings.TrimSpace(value)
		if value != "" {
			return value
		}
	}
	return fmt.Sprintf("query %d", index+1)
}

func blastRunLabelName(index int, item BlastQueryItemView) string {
	lines := make([]string, 0)
	if label := strings.TrimSpace(item.FamilyName); label != "" {
		lines = append(lines, "["+label+"]")
	}
	if label := strings.TrimSpace(item.MemberLabel); label != "" {
		lines = append(lines, splitPromptDisplayLines(label)...)
	} else if label := strings.TrimSpace(item.LabelName); label != "" {
		lines = append(lines, label)
	}
	if len(lines) == 0 {
		return blastRunGeneLabel(index, item)
	}
	return strings.Join(uniquePromptDisplayLines(lines), "\n")
}

func splitPromptDisplayLines(value string) []string {
	raw := strings.Split(strings.ReplaceAll(strings.TrimSpace(value), "\r", ""), "\n")
	out := make([]string, 0, len(raw))
	for _, line := range raw {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

func keywordDetailFASTACacheKey(row model.KeywordResultRow) string {
	return strings.Join([]string{
		"keyword",
		strings.ToLower(strings.TrimSpace(row.SourceDatabase)),
		strings.TrimSpace(row.SequenceID),
		strings.TrimSpace(row.TranscriptID),
		strings.TrimSpace(row.GeneIdentifier),
	}, "|")
}

func blastDetailFASTACacheKey(row model.BlastResultRow) string {
	return strings.Join([]string{
		"blast",
		strings.ToLower(strings.TrimSpace(row.SourceDatabase)),
		strconv.Itoa(row.TargetID),
		strings.TrimSpace(row.SequenceID),
		strings.TrimSpace(row.TranscriptID),
		strings.TrimSpace(row.Protein),
	}, "|")
}

func detailFASTALoadItem() tui.DetailItem {
	return tui.DetailItem{
		Label:    "FASTA",
		Value:    "Sequence not loaded yet.",
		AutoLoad: true,
	}
}

func detailFASTALoadedItem(value string) tui.DetailItem {
	return tui.DetailItem{
		Label: "FASTA",
		Value: strings.TrimSpace(value),
	}
}

func detailFASTAUnavailableItem(err error) tui.DetailItem {
	message := "Sequence is unavailable for this row."
	if err != nil {
		message = "Sequence is unavailable for this row: " + err.Error()
	}
	return tui.DetailItem{
		Label: "FASTA",
		Value: message,
	}
}

func detailPageFromIDs(title string, ids []string, values map[string]string, label func(id string) string, display func(id string, value string) string, include func(id string) bool) tui.DetailPage {
	items := make([]tui.DetailItem, 0, len(ids))
	for _, id := range ids {
		if include != nil && !include(id) {
			continue
		}
		items = append(items, tui.DetailItem{
			Label: label(id),
			Value: display(id, values[id]),
		})
	}
	if len(items) == 0 {
		return tui.DetailPage{}
	}
	return tui.DetailPage{Title: title, Items: items}
}

func appendDetailPageIfNotEmpty(pages []tui.DetailPage, page tui.DetailPage) []tui.DetailPage {
	if len(page.Items) == 0 {
		return pages
	}
	return append(pages, page)
}

func keywordExtraDetailPage(row model.KeywordResultRow) tui.DetailPage {
	if len(row.ExtraColumns) == 0 {
		return tui.DetailPage{}
	}
	keys := make([]string, 0, len(row.ExtraColumns))
	for key := range row.ExtraColumns {
		if keywordExtraDetailHidden(key) {
			continue
		}
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		return tui.DetailPage{}
	}
	sort.Strings(keys)
	items := make([]tui.DetailItem, 0, len(keys))
	for _, key := range keys {
		items = append(items, tui.DetailItem{
			Label: ColumnDetailLabel(key, ColumnDisplayOptions{}),
			Value: displayPreviewValue(row.ExtraColumns[key]),
		})
	}
	return tui.DetailPage{Title: "Extra", Items: items}
}

func keywordExtraDetailHidden(key string) bool {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "plaza_fasta", "plaza_fasta_header", "plaza_protein_sequence",
		"ncbi_fasta", "ncbi_fasta_header", "ncbi_protein_sequence",
		"cyp_fasta", "cyp_fasta_header", "cyp_sequence",
		"protein_sequence", "sequence", "peptide_sequence", "fasta_sequence", "attr_translation":
		return true
	default:
		return false
	}
}

func keywordInlineDetailFASTA(row model.KeywordResultRow) string {
	if row.ExtraColumns == nil {
		return ""
	}
	header := firstNonEmptyText(strings.TrimSpace(row.ExtraColumns["plaza_fasta_header"]), strings.TrimSpace(row.ExtraColumns["ncbi_fasta_header"]), strings.TrimSpace(row.ExtraColumns["cyp_fasta_header"]))
	if raw := firstNonEmptyText(strings.TrimSpace(row.ExtraColumns["plaza_fasta"]), strings.TrimSpace(row.ExtraColumns["ncbi_fasta"]), strings.TrimSpace(row.ExtraColumns["cyp_fasta"])); raw != "" {
		rawHeader, sequence := splitDetailFASTA(raw)
		if rawHeader != "" {
			header = rawHeader
		}
		if sequence != "" {
			return formatInlineDetailFASTA(header, sequence)
		}
	}
	for _, key := range []string{"plaza_protein_sequence", "ncbi_protein_sequence", "cyp_sequence", "protein_sequence", "sequence", "peptide_sequence", "fasta_sequence", "attr_translation"} {
		value := strings.TrimSpace(row.ExtraColumns[key])
		if value == "" {
			continue
		}
		if strings.HasPrefix(value, ">") {
			rawHeader, sequence := splitDetailFASTA(value)
			if rawHeader != "" && sequence != "" {
				return formatInlineDetailFASTA(rawHeader, sequence)
			}
		}
		return formatInlineDetailFASTA(firstNonEmptyText(header, keywordDetailFASTAHeader(row)), value)
	}
	return ""
}

func keywordDetailFASTAHeader(row model.KeywordResultRow) string {
	parts := make([]string, 0, 2)
	if label := strings.TrimSpace(row.SequenceHeaderLabel); label != "" {
		parts = append(parts, label)
	}
	if transcript := strings.TrimSpace(row.TranscriptID); transcript != "" {
		parts = append(parts, transcript)
	}
	if len(parts) == 0 {
		parts = append(parts, strings.TrimSpace(firstNonEmptyText(row.SequenceID, row.ProteinID, row.GeneIdentifier)))
	}
	header := strings.TrimSpace(strings.Join(parts, "|"))
	if header == "" {
		header = "sequence"
	}
	if label := strings.TrimSpace(keywordLabelName(row)); label != "" {
		header += " (" + label + ")"
	}
	return ">" + header
}

func splitDetailFASTA(value string) (string, string) {
	value = strings.TrimSpace(strings.ReplaceAll(value, "\r", ""))
	if value == "" {
		return "", ""
	}
	lines := strings.Split(value, "\n")
	header := ""
	sequenceParts := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if header == "" && strings.HasPrefix(line, ">") {
			header = line
			continue
		}
		if strings.HasPrefix(line, ">") {
			continue
		}
		sequenceParts = append(sequenceParts, line)
	}
	return header, cleanDetailSequence(strings.Join(sequenceParts, ""))
}

func formatInlineDetailFASTA(header string, sequence string) string {
	header = strings.TrimSpace(header)
	if header == "" {
		header = ">sequence"
	}
	if !strings.HasPrefix(header, ">") {
		header = ">" + header
	}
	sequence = cleanDetailSequence(sequence)
	if sequence == "" {
		return header
	}
	return header + "\n" + sequence
}

func cleanDetailSequence(sequence string) string {
	sequence = strings.TrimSpace(sequence)
	if sequence == "" {
		return ""
	}
	lines := strings.Split(strings.ReplaceAll(sequence, "\r", ""), "\n")
	parts := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, ">") {
			continue
		}
		parts = append(parts, line)
	}
	cleaned := strings.ToUpper(strings.Join(parts, ""))
	cleaned = strings.ReplaceAll(cleaned, " ", "")
	cleaned = strings.ReplaceAll(cleaned, "\t", "")
	return cleaned
}

func blastRowPrimaryDetailIDs(row model.BlastResultRow) []string {
	all := blastDetailColumnIDsForRow(row)
	out := make([]string, 0, len(all))
	for _, id := range all {
		if blastColumnIsUniProtReference(id) || blastColumnIsInterProReference(id) {
			continue
		}
		out = append(out, id)
	}
	return out
}

func uniquePromptDisplayLines(lines []string) []string {
	out := make([]string, 0, len(lines))
	seen := map[string]struct{}{}
	for _, line := range lines {
		key := strings.ToLower(strings.TrimSpace(line))
		if key == "" {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, strings.TrimSpace(line))
	}
	return out
}

func blastRowsBackTarget() error {
	return ErrBackToQueryInput
}

func (p *Prompter) selectBlastRows(rows []model.BlastResultRow, allowDoneAll bool, backTarget error) (BlastRowSelection, error) {
	return p.selectBlastRowsWithInitial(rows, allowDoneAll, backTarget, nil, nil)
}

func (p *Prompter) selectBlastRowsWithInitial(rows []model.BlastResultRow, allowDoneAll bool, backTarget error, initial []bool, initialFilterFlags []bool) (BlastRowSelection, error) {
	if len(rows) == 0 {
		return BlastRowSelection{}, nil
	}

	selected := make([]bool, len(rows))
	for i := range selected {
		selected[i] = true
	}
	prepared, err := prepareResultTableValue(tui.TaskPage{
		Path:        p.blastTUIPath("BLAST input", "BLAST results", "Loading"),
		Title:       "Loading BLAST results",
		Description: "Preparing the BLAST result table.",
		Initial:     "Loading BLAST results...",
	}, p.consumeBlastResultTableCue(), notifyaudio.PlayBlastResult, func(update func(string)) (struct {
		columns   []tui.TableColumn
		tableRows []tui.TableRow
	}, error) {
		taskUpdate := promptTaskUpdate(update)
		taskUpdate("Preparing BLAST result rows...")
		columns, tableRows := buildBlastSelectionTable(rows)
		taskUpdate("BLAST result table is ready.")
		return struct {
			columns   []tui.TableColumn
			tableRows []tui.TableRow
		}{
			columns:   columns,
			tableRows: tableRows,
		}, nil
	})
	if err != nil {
		return BlastRowSelection{}, err
	}
	columns := prepared.columns
	tableRows := prepared.tableRows
	stateKey := tableStateKey("blast", columns, tableRows)
	if cached, ok := p.blastSelections[stateKey]; ok && len(cached) == len(rows) {
		selected = append([]bool(nil), cached...)
	} else if len(initial) == len(rows) {
		selected = append([]bool(nil), initial...)
	}
	filterFlags := make([]bool, len(rows))
	if cachedFlags, ok := p.blastFilterFlags[stateKey]; ok && len(cachedFlags) == len(rows) {
		filterFlags = append([]bool(nil), cachedFlags...)
	} else if len(initialFilterFlags) == len(rows) {
		filterFlags = append([]bool(nil), initialFilterFlags...)
	}
	filterSettings := p.blastFilterSettings
	filterApplied := anyPromptBool(filterFlags)
	filterCleared := false
	exportHint := "Ctrl+G exports selected rows"
	if allowDoneAll {
		exportHint = "Ctrl+G opens export scope for current or all tables"
	}
	for {
		result, err := tui.RunRowSelectionPage(tui.RowSelectionPage{
			Path:         p.blastTUIPath("BLAST input", "BLAST results", "Row selection"),
			Title:        "BLAST row selection",
			Description:  fmt.Sprintf("%d/%d rows currently selected. Review and toggle rows before choosing an action.", countSelected(selected), len(rows)),
			Columns:      columns,
			Rows:         tableRows,
			Selected:     selected,
			FilterFlags:  filterFlags,
			Sort:         tui.TableSort{Column: -1, Direction: tui.SortAscending},
			AllowFilter:  blastRowsHaveAllExternalReferences(rows),
			FilterText:   tui.ButtonFilter,
			AllowDoneAll: allowDoneAll,
			AllowBack:    true,
			AllowHome:    p.allowHome(true),
			ConfirmText:  tui.ButtonView,
			GenerateText: tui.ButtonExport,
			DetailAction: "blast",
			ExtraActions: []tui.Action{
				{Value: "canvas", Label: "Create canvas", Shortcut: "F3", Primary: true},
			},
			Hints:         []string{exportHint},
			State:         p.rowStates[stateKey],
			AliasColumnID: "label_name",
			LoadAliases: func(rowIndex int) tui.RowAliasChoices {
				if rowIndex < 0 || rowIndex >= len(rows) {
					return tui.RowAliasChoices{}
				}
				return blastRowAliasChoices(rows[rowIndex])
			},
			ApplyAlias: func(rowIndex int, alias string) (tui.TableRow, error) {
				alias = strings.TrimSpace(alias)
				if alias == "" {
					return tui.TableRow{}, fmt.Errorf("alias labelname cannot be empty")
				}
				if rowIndex < 0 || rowIndex >= len(rows) || rowIndex >= len(tableRows) {
					return tui.TableRow{}, fmt.Errorf("no BLAST row is selected")
				}
				row := blastRowWithSelectedAlias(rows[rowIndex], alias)
				rows[rowIndex] = row
				_, refreshedRows := buildBlastSelectionTable(rows)
				if rowIndex >= len(refreshedRows) {
					return tui.TableRow{}, fmt.Errorf("updated BLAST row is unavailable")
				}
				tableRows[rowIndex] = refreshedRows[rowIndex]
				return tableRows[rowIndex], nil
			},
			LoadDetail: func(ctx context.Context, rowIndex int, pageIndex int, itemIndex int) (tui.DetailItem, bool, error) {
				p.detailLoadMu.Lock()
				defer p.detailLoadMu.Unlock()
				if rowIndex < 0 || rowIndex >= len(rows) {
					return tui.DetailItem{}, false, nil
				}
				if !detailPageIsFASTA(pageIndex, itemIndex, len(blastRowDetailPages(rows[rowIndex]))) {
					return tui.DetailItem{}, false, nil
				}
				row := rows[rowIndex]
				cacheKey := blastDetailFASTACacheKey(row)
				if cached := strings.TrimSpace(p.detailFASTACache[cacheKey]); cached != "" {
					return detailFASTALoadedItem(cached), true, nil
				}
				if p.loadBlastFASTA == nil {
					return tui.DetailItem{
						Label:       "FASTA",
						Value:       "Sequence loading is unavailable in this context.",
						ActionLabel: "Click here",
						ActionHint:  "or press Enter to retry",
						ActionKey:   "Enter",
					}, true, nil
				}
				sequence, err := p.loadBlastFASTA(ctx, row)
				if err != nil {
					return detailFASTAUnavailableItem(err), true, nil
				}
				p.detailFASTACache[cacheKey] = strings.TrimSpace(sequence)
				return detailFASTALoadedItem(sequence), true, nil
			},
		})
		if err != nil {
			return BlastRowSelection{}, err
		}
		p.rowStates[stateKey] = result.State
		if navErr := tuiNavError(result.Nav, backTarget); navErr != nil {
			p.blastSelections[stateKey] = append([]bool(nil), result.Selected...)
			p.blastFilterFlags[stateKey] = append([]bool(nil), result.FilterFlags...)
			return BlastRowSelection{}, navErr
		}
		selected = result.Selected
		filterFlags = result.FilterFlags
		p.blastSelections[stateKey] = append([]bool(nil), selected...)
		p.blastFilterFlags[stateKey] = append([]bool(nil), filterFlags...)
		if result.FilterRequested {
			if err := p.UniversalFilter(p.blastTUIPath("BLAST input", "BLAST results", "New Universal Filter")); err != nil {
				return BlastRowSelection{}, err
			}
			continue
		}
		if legacyBlastFilterRuntimeEnabled && result.FilterRequested {
			filterResult, settingsErr := p.BlastFilterSettings(ErrBackToRowSelection)
			if settingsErr != nil {
				if errors.Is(settingsErr, ErrBackToRowSelection) {
					continue
				}
				return BlastRowSelection{}, settingsErr
			}
			if filterResult.ClearFilter {
				filterSettings = filterResult.Settings
				filterApplied = false
				filterCleared = true
				cleared, clearErr := p.clearBlastFilterWithProgress(len(rows))
				if clearErr != nil {
					if blastFilterTaskCancelled(clearErr) {
						continue
					}
					return BlastRowSelection{}, clearErr
				}
				if len(cleared.Selected) == len(rows) {
					selected = append([]bool(nil), cleared.Selected...)
				}
				if len(cleared.Flags) == len(rows) {
					filterFlags = append([]bool(nil), cleared.Flags...)
				}
				p.blastSelections[stateKey] = append([]bool(nil), selected...)
				p.blastFilterFlags[stateKey] = append([]bool(nil), filterFlags...)
				result.Selected = append([]bool(nil), selected...)
				result.FilterFlags = append([]bool(nil), filterFlags...)
				continue
			}
			suggestion, suggestErr := p.blastFilterSuggestionWithProgress(BlastFilterRequest{
				Rows:     rows,
				Selected: selected,
				Settings: filterResult.Settings,
			})
			if suggestErr != nil {
				if blastFilterTaskCancelled(suggestErr) {
					continue
				}
				return BlastRowSelection{}, suggestErr
			}
			if len(suggestion.Selected) == len(rows) {
				selected = append([]bool(nil), suggestion.Selected...)
			}
			if len(suggestion.Flags) == len(rows) {
				filterFlags = append([]bool(nil), suggestion.Flags...)
			}
			filterSettings = suggestion.Settings
			filterApplied = true
			filterCleared = false
			p.blastSelections[stateKey] = append([]bool(nil), selected...)
			p.blastFilterFlags[stateKey] = append([]bool(nil), filterFlags...)
			continue
		}
		if result.Action == "blast" {
			if result.ActionRow >= 0 && result.ActionRow < len(rows) {
				return BlastRowSelection{Rows: []model.BlastResultRow{rows[result.ActionRow]}, RunBlast: true}, nil
			}
			chosen := make([]model.BlastResultRow, 0, len(rows))
			for i, ok := range selected {
				if ok && i < len(rows) {
					chosen = append(chosen, rows[i])
				}
			}
			return BlastRowSelection{Rows: chosen, RunBlast: true}, nil
		}
		chosen := make([]model.BlastResultRow, 0, len(rows))
		chosenNumbers := make([]int, 0, len(rows))
		for i, ok := range selected {
			if ok {
				chosen = append(chosen, rows[i])
				chosenNumbers = append(chosenNumbers, i+1)
			}
		}
		if result.Action == "canvas" {
			if result.ActionRow >= 0 && result.ActionRow < len(rows) {
				return BlastRowSelection{Rows: []model.BlastResultRow{rows[result.ActionRow]}, CreateCanvas: true}, nil
			}
			return BlastRowSelection{Rows: chosen, CreateCanvas: true}, nil
		}
		if len(chosen) == 0 {
			return BlastRowSelection{}, fmt.Errorf("no rows selected")
		}
		if result.GenerateFile {
			return BlastRowSelection{
				Rows:           chosen,
				GenerateFile:   true,
				DoneAll:        result.DoneAll,
				RowNumbers:     chosenNumbers,
				Selected:       append([]bool(nil), selected...),
				FilterFlags:    append([]bool(nil), result.FilterFlags...),
				FilterSettings: filterSettings,
				FilterApplied:  filterApplied,
				FilterCleared:  filterCleared,
			}, nil
		}
	}
}

func anyPromptFilterFlagsByRun(items []tui.BlastRunItem) bool {
	for _, item := range items {
		if anyPromptBool(item.FilterFlags) {
			return true
		}
	}
	return false
}

func anyPromptBool(values []bool) bool {
	for _, value := range values {
		if value {
			return true
		}
	}
	return false
}

func buildKeywordSelectionTable(rows []model.KeywordResultRow) ([]tui.TableColumn, []tui.TableRow) {
	defs := keywordDisplayColumns(rows)
	columns := make([]tui.TableColumn, 0, len(defs))
	for _, def := range defs {
		columns = append(columns, tui.TableColumn{
			ID:        def.ID,
			Header:    def.Header,
			Sortable:  def.Sortable,
			Reference: def.Reference,
			Help:      def.Help,
		})
	}
	tableRows := make([]tui.TableRow, 0, len(rows))
	for _, row := range rows {
		cells := make([]string, 0, len(defs))
		for _, def := range defs {
			cells = append(cells, tableDisplayValueForColumn(def.ID, def.Value(row)))
		}
		tableRows = append(tableRows, tui.TableRow{
			Cells:       cells,
			Group:       strings.TrimSpace(row.SearchTerm),
			Detail:      keywordRowDetail(row),
			DetailPages: keywordRowDetailPages(row),
		})
	}
	return columns, tableRows
}

func keywordRowAliasChoices(row model.KeywordResultRow) tui.RowAliasChoices {
	aliases := splitPromptAliasText(row.PhgoAliases)
	if len(aliases) == 0 {
		aliases = splitPromptAliasText(row.Aliases)
	}
	return tui.RowAliasChoices{
		LabelName: strings.TrimSpace(row.LabelName),
		Aliases:   aliases,
	}
}

func keywordRowWithSelectedAlias(row model.KeywordResultRow, alias string) model.KeywordResultRow {
	alias = strings.TrimSpace(alias)
	row.LabelName = alias
	row.LabelNameType = "user selected alias"
	row.PhgoAliases = promptAliasTextWithPinned(alias, row.PhgoAliases)
	return row
}

func blastRowAliasChoices(row model.BlastResultRow) tui.RowAliasChoices {
	aliases := splitPromptAliasText(row.PhgoAliases)
	if len(aliases) == 0 {
		aliases = splitPromptAliasText(strings.Join([]string{
			row.UniProtGeneNames,
			row.FamilyMemberLabels,
			row.FamilySemanticAliasTokens,
			row.Protein,
			row.SubjectID,
			row.SequenceID,
			row.TranscriptID,
			row.BlastLabelName,
		}, "; "))
	}
	label := strings.TrimSpace(row.LabelName)
	return tui.RowAliasChoices{LabelName: label, Aliases: uniquePromptStrings(append([]string{label}, aliases...))}
}

func blastRowWithSelectedAlias(row model.BlastResultRow, alias string) model.BlastResultRow {
	alias = strings.TrimSpace(alias)
	row.LabelName = alias
	row.LabelNameType = "user selected alias"
	row.PhgoAliases = promptAliasTextWithPinned(alias, row.PhgoAliases)
	return row
}

func canvasRowAliasChoices(row model.CanvasRow) tui.RowAliasChoices {
	switch row.Kind {
	case model.CanvasKindKeyword:
		if row.KeywordRow != nil {
			return keywordRowAliasChoices(*row.KeywordRow)
		}
	case model.CanvasKindBlast:
		if row.BlastRow != nil {
			return blastRowAliasChoices(*row.BlastRow)
		}
	case model.CanvasKindFasta:
		if row.FASTA != nil {
			aliases := splitPromptAliasText(row.FASTA.PhgoAliases)
			if len(aliases) == 0 {
				aliases = splitPromptAliasText(strings.Join([]string{
					row.FASTA.Aliases,
					row.FASTA.Symbols,
					row.FASTA.Synonyms,
					row.FASTA.Annotation,
					row.FASTA.ProteinID,
					row.FASTA.TranscriptID,
					row.FASTA.GeneID,
					row.FASTA.PreferredSequenceID,
				}, "; "))
			}
			label := strings.TrimSpace(firstNonEmptyText(
				row.FASTA.LabelName,
				row.FASTA.PreferredSequenceID,
				row.FASTA.ProteinID,
				row.FASTA.TranscriptID,
				row.FASTA.GeneID,
				firstFastaHeaderToken(row.FASTA.Annotation),
			))
			return tui.RowAliasChoices{LabelName: label, Aliases: uniquePromptStrings(append([]string{label}, aliases...))}
		}
	}
	return tui.RowAliasChoices{}
}

func canvasRowWithSelectedAlias(row model.CanvasRow, alias string) model.CanvasRow {
	alias = strings.TrimSpace(alias)
	if alias == "" {
		return row
	}
	switch row.Kind {
	case model.CanvasKindKeyword:
		if row.KeywordRow != nil {
			next := keywordRowWithSelectedAlias(*row.KeywordRow, alias)
			row.KeywordRow = &next
		}
	case model.CanvasKindBlast:
		if row.BlastRow != nil {
			next := blastRowWithSelectedAlias(*row.BlastRow, alias)
			row.BlastRow = &next
		}
	case model.CanvasKindFasta:
		if row.FASTA != nil {
			next := *row.FASTA
			next.LabelName = alias
			next.PhgoAliases = promptAliasTextWithPinned(alias, next.PhgoAliases)
			row.FASTA = &next
		}
	}
	return row
}

func canvasRowWithDisplayName(row model.CanvasRow, name string) model.CanvasRow {
	row.DisplayName = strings.TrimSpace(name)
	row.DisplayNameLocked = true
	return row
}

func canvasRowWithTreeDisplayName(row model.CanvasRow, name string) model.CanvasRow {
	row.DisplayName = strings.TrimSpace(name)
	return row
}

func canvasRowDisplayName(row model.CanvasRow, fallback string) string {
	if name := strings.TrimSpace(row.DisplayName); name != "" {
		return name
	}
	if name := canvasRowColumnValue(row, "label_name", fallback); name != "" {
		return name
	}
	return canvasRowOriginalHead(row, fallback)
}

func canvasRowOriginalHead(row model.CanvasRow, fallback string) string {
	switch row.Kind {
	case model.CanvasKindFasta:
		if row.FASTA != nil {
			return canvasFastaHead(*row.FASTA, fallback)
		}
	case model.CanvasKindKeyword:
		if row.KeywordRow != nil {
			return strings.TrimSpace(firstNonEmptyText(row.KeywordRow.SequenceHeaderLabel, row.KeywordRow.ProteinID, row.KeywordRow.TranscriptID, row.KeywordRow.GeneIdentifier, row.KeywordRow.LabelName, fallback))
		}
	case model.CanvasKindBlast:
		if row.BlastRow != nil {
			return strings.TrimSpace(firstNonEmptyText(row.BlastRow.SubjectID, row.BlastRow.Protein, row.BlastRow.SequenceID, row.BlastRow.TranscriptID, row.BlastRow.LabelName, fallback))
		}
	}
	return strings.TrimSpace(fallback)
}

func canvasRowColumnValue(row model.CanvasRow, columnID string, fallback string) string {
	columnID = strings.TrimSpace(columnID)
	switch columnID {
	case phylo.PHgoDisplayNameSource:
		return canvasPHgoLabel(row, fallback)
	case phylo.YTDisplayNameSource:
		return canvasYTLabel(row, fallback)
	case phylo.YTV2DisplayNameSource:
		return canvasYTV2Label(row, fallback)
	case "source_type":
		switch row.Kind {
		case model.CanvasKindFasta:
			if row.FASTA != nil {
				return strings.TrimSpace(firstNonEmptyText(row.FASTA.SourceDatabase, string(model.CanvasKindFasta)))
			}
		case model.CanvasKindKeyword:
			if row.KeywordRow != nil {
				return strings.TrimSpace(firstNonEmptyText(row.KeywordRow.SourceDatabase, string(model.CanvasKindKeyword)))
			}
		case model.CanvasKindBlast:
			if row.BlastRow != nil {
				return strings.TrimSpace(firstNonEmptyText(row.BlastRow.SourceDatabase, string(model.CanvasKindBlast)))
			}
		}
		return ""
	case "head":
		switch row.Kind {
		case model.CanvasKindFasta:
			if row.FASTA != nil {
				return canvasFastaHead(*row.FASTA, fallback)
			}
		case model.CanvasKindKeyword:
			if row.KeywordRow != nil {
				return strings.TrimSpace(firstNonEmptyText(row.KeywordRow.SequenceHeaderLabel, row.KeywordRow.ProteinID, row.KeywordRow.TranscriptID, row.KeywordRow.GeneIdentifier))
			}
		case model.CanvasKindBlast:
			if row.BlastRow != nil {
				return strings.TrimSpace(firstNonEmptyText(row.BlastRow.SubjectID, row.BlastRow.Protein, row.BlastRow.SequenceID))
			}
		}
		return ""
	case "species":
		switch row.Kind {
		case model.CanvasKindFasta:
			if row.FASTA != nil {
				return strings.TrimSpace(row.FASTA.OrganismShort)
			}
		case model.CanvasKindKeyword:
			if row.KeywordRow != nil {
				return strings.TrimSpace(row.KeywordRow.Genome)
			}
		case model.CanvasKindBlast:
			if row.BlastRow != nil {
				return strings.TrimSpace(row.BlastRow.Species)
			}
		}
		return ""
	case "label_name":
		switch row.Kind {
		case model.CanvasKindFasta:
			if row.FASTA != nil {
				return strings.TrimSpace(row.FASTA.LabelName)
			}
		case model.CanvasKindKeyword:
			if row.KeywordRow != nil {
				return strings.TrimSpace(row.KeywordRow.LabelName)
			}
		case model.CanvasKindBlast:
			if row.BlastRow != nil {
				return strings.TrimSpace(row.BlastRow.LabelName)
			}
		}
		return ""
	case "gene_id":
		switch row.Kind {
		case model.CanvasKindFasta:
			if row.FASTA != nil {
				return strings.TrimSpace(row.FASTA.GeneID)
			}
		case model.CanvasKindKeyword:
			if row.KeywordRow != nil {
				return canvasKeywordGeneID(*row.KeywordRow)
			}
		case model.CanvasKindBlast:
			if row.BlastRow != nil {
				return strings.TrimSpace(firstNonEmptyText(row.BlastRow.SequenceID, row.BlastRow.TranscriptID, row.BlastRow.SubjectID, row.BlastRow.Protein))
			}
		}
		return ""
	case "source_label_name":
		switch row.Kind {
		case model.CanvasKindFasta:
			if row.FASTA != nil {
				return strings.TrimSpace(row.FASTA.BlastSourceLabelName)
			}
		case model.CanvasKindBlast:
			if row.BlastRow != nil {
				return strings.TrimSpace(row.BlastRow.BlastLabelName)
			}
		}
		return ""
	case "source_gene_id":
		switch row.Kind {
		case model.CanvasKindFasta:
			if row.FASTA != nil {
				return strings.TrimSpace(row.FASTA.BlastSourceGeneID)
			}
		case model.CanvasKindBlast:
			if row.BlastRow != nil {
				return strings.TrimSpace(row.BlastRow.BlastGeneID)
			}
		}
		return ""
	case "display_name":
		return strings.TrimSpace(row.DisplayName)
	default:
		return canvasRowActiveColumnValue(row, columnID)
	}
}

func canvasRowActiveColumnValue(row model.CanvasRow, columnID string) string {
	columnID = strings.TrimSpace(columnID)
	if columnID == "" {
		return ""
	}
	switch row.Kind {
	case model.CanvasKindKeyword:
		if row.KeywordRow != nil {
			return keywordColumnValue(*row.KeywordRow, columnID)
		}
	case model.CanvasKindBlast:
		if row.BlastRow != nil {
			return blastColumnValue(*row.BlastRow, columnID)
		}
	case model.CanvasKindFasta:
		if row.FASTA != nil {
			return canvasFastaActiveColumnValue(*row.FASTA, columnID)
		}
	}
	return ""
}

func canvasFastaActiveColumnValue(source model.QuerySequenceSource, columnID string) string {
	switch strings.TrimSpace(columnID) {
	case "source_database":
		return strings.TrimSpace(source.SourceDatabase)
	case "label_name":
		return strings.TrimSpace(source.LabelName)
	case "phgo_alias":
		return strings.TrimSpace(source.PhgoAliases)
	case "alias":
		return strings.TrimSpace(source.Aliases)
	case "symbols":
		return strings.TrimSpace(source.Symbols)
	case "synonyms":
		return strings.TrimSpace(source.Synonyms)
	case "auto_define":
		return strings.TrimSpace(source.AutoDefine)
	case "gene_identifier", "geneid", "gene_id":
		return strings.TrimSpace(source.GeneID)
	case "transcript", "transcript_id":
		return strings.TrimSpace(source.TranscriptID)
	case "protein_id", "protein":
		return strings.TrimSpace(source.ProteinID)
	case "sequence_id":
		return strings.TrimSpace(source.PreferredSequenceID)
	case "genome", "species":
		return strings.TrimSpace(source.OrganismShort)
	case "description", "discripition", "annotation", "defline":
		return strings.TrimSpace(source.Annotation)
	case "blast_labelname":
		return strings.TrimSpace(source.BlastSourceLabelName)
	case "blast_geneid":
		return strings.TrimSpace(source.BlastSourceGeneID)
	default:
		return ""
	}
}

func keywordColumnValue(row model.KeywordResultRow, columnID string) string {
	columnID = strings.TrimSpace(columnID)
	if columnID == "" {
		return ""
	}
	for _, def := range keywordDisplayColumns([]model.KeywordResultRow{row}) {
		if def.ID == columnID && def.Value != nil {
			return strings.TrimSpace(def.Value(row))
		}
	}
	values := map[string]string{
		"source_database":       row.SourceDatabase,
		"search_term":           row.SearchTerm,
		"search_type":           row.SearchType,
		"label_name":            keywordLabelName(row),
		"labelname_type":        row.LabelNameType,
		"phgo_alias":            keywordPhgoAliases(row),
		"gene_locus":            row.GeneLocus,
		"protein_id":            row.ProteinID,
		"transcript":            row.TranscriptID,
		"transcript_id":         row.TranscriptID,
		"gene_identifier":       row.GeneIdentifier,
		"geneid":                canvasKeywordGeneID(row),
		"gene_id":               canvasKeywordGeneID(row),
		"genome":                row.Genome,
		"species":               row.Genome,
		"location":              row.Location,
		"alias":                 row.Aliases,
		"symbols":               row.Symbols,
		"synonyms":              row.Synonyms,
		"uniprot":               row.UniProt,
		"description":           row.Description,
		"comments":              row.Comments,
		"auto_define":           row.AutoDefine,
		"gene_report_url":       row.GeneReportURL,
		"sequence_header_label": row.SequenceHeaderLabel,
		"sequence_id":           row.SequenceID,
	}
	if value, ok := values[columnID]; ok {
		return strings.TrimSpace(value)
	}
	if row.ExtraColumns != nil {
		return strings.TrimSpace(row.ExtraColumns[columnID])
	}
	return ""
}

func blastColumnValue(row model.BlastResultRow, columnID string) string {
	columnID = strings.TrimSpace(columnID)
	if columnID == "" {
		return ""
	}
	for _, def := range blastDisplayColumns([]model.BlastResultRow{row}) {
		if def.ID == columnID && def.Value != nil {
			return strings.TrimSpace(def.Value(row))
		}
	}
	values := map[string]string{
		"source_database":      row.SourceDatabase,
		"blast_program":        row.BlastProgram,
		"label_name":           blastLabelName(row),
		"labelname_type":       row.LabelNameType,
		"phgo_alias":           row.PhgoAliases,
		"blast_labelname":      row.BlastLabelName,
		"blast_geneid":         row.BlastGeneID,
		"protein":              firstNonEmptyText(row.Protein, row.SubjectID),
		"subject_id":           firstNonEmptyText(row.SubjectID, row.Protein),
		"species":              row.Species,
		"e_value":              row.EValue,
		"percent_identity":     fmt.Sprintf("%.2f", row.PercentIdentity),
		"uniprot_accession":    row.UniProtAccession,
		"uniprot_entry_name":   row.UniProtEntryName,
		"uniprot_reviewed":     row.UniProtReviewed,
		"uniprot_protein_name": row.UniProtProteinName,
		"uniprot_gene_names":   row.UniProtGeneNames,
		"uniprot_keywords":     row.UniProtKeywords,
		"uniprot_ec":           row.UniProtEC,
		"uniprot_go":           row.UniProtGO,
		"target_uniprot_canonical_length_percent": row.TargetUniProtCanonicalLengthPercent,
		"align_query_length_percent":              blastAlignQueryLengthPercent(row),
		"phgo_motif_matches":                      row.PhgoMotifMatches,
		"interpro_entry_name":                     row.InterProEntryName,
		"interpro_entry_type":                     row.InterProEntryType,
		"interpro_coverage_percent":               row.InterProCoveragePercent,
		"interpro_match_regions":                  row.InterProMatchRegions,
		"interpro_accessions":                     row.InterProAccessions,
		"interpro_signature_accessions":           row.InterProSignatureAccessions,
		"interpro_pfam_accessions":                row.InterProPfamAccessions,
		"target_length":                           fmt.Sprintf("%d", row.TargetLength),
		"align_len":                               fmt.Sprintf("%d", row.AlignLength),
		"strands":                                 row.Strands,
		"query_id":                                row.QueryID,
		"query_from":                              fmt.Sprintf("%d", row.QueryFrom),
		"query_to":                                fmt.Sprintf("%d", row.QueryTo),
		"target_from":                             fmt.Sprintf("%d", row.TargetFrom),
		"target_to":                               fmt.Sprintf("%d", row.TargetTo),
		"bitscore":                                fmt.Sprintf("%.2f", row.Bitscore),
		"mismatches":                              fmt.Sprintf("%d", row.Mismatches),
		"gap_openings":                            fmt.Sprintf("%d", row.GapOpenings),
		"identical":                               fmt.Sprintf("%d", row.Identical),
		"positives":                               fmt.Sprintf("%d", row.Positives),
		"gaps":                                    fmt.Sprintf("%d", row.Gaps),
		"query_length":                            fmt.Sprintf("%d", row.QueryLength),
		"query_label_name":                        row.QueryLabelName,
		"query_phgo_alias":                        row.QueryPhgoAliases,
		"query_sequence":                          row.QuerySequence,
		"query_gene_id":                           row.QueryGeneID,
		"query_protein_id":                        row.QueryProteinID,
		"query_transcript_id":                     row.QueryTranscriptID,
		"query_source_database":                   row.QuerySourceDatabase,
		"query_organism":                          row.QueryOrganism,
		"query_annotation":                        row.QueryAnnotation,
		"query_uniprot_accession":                 row.QueryUniProtAccession,
		"query_motif_matches":                     row.QueryMotifMatches,
		"query_interpro_entry_name":               row.QueryInterProEntryName,
		"query_interpro_entry_type":               row.QueryInterProEntryType,
		"query_interpro_coverage_percent":         row.QueryInterProCoveragePercent,
		"query_interpro_match_regions":            row.QueryInterProMatchRegions,
		"query_interpro_accessions":               row.QueryInterProAccessions,
		"query_interpro_signature_accessions":     row.QueryInterProSignatureAccessions,
		"query_interpro_pfam_accessions":          row.QueryInterProPfamAccessions,
		"uniprot_canonical_length":                row.UniProtCanonicalLength,
		"jbrowse_name":                            row.JBrowseName,
		"target_id":                               fmt.Sprintf("%d", row.TargetID),
		"sequence_id":                             row.SequenceID,
		"transcript_id":                           row.TranscriptID,
		"transcript":                              row.TranscriptID,
		"defline":                                 row.Defline,
		"description":                             row.Defline,
		"gene_report_url":                         row.GeneReportURL,
	}
	if value, ok := values[columnID]; ok {
		return strings.TrimSpace(value)
	}
	return ""
}

func canvasDisplayNameSourceColumnIDs(columns []tui.TableColumn) []string {
	out := make([]string, 0, len(columns))
	for _, column := range columns {
		id := strings.TrimSpace(column.ID)
		if id == "" {
			continue
		}
		switch id {
		case "display_name", "source_row":
			continue
		default:
			out = append(out, id)
		}
	}
	return out
}

func applyCanvasDisplayNameSource(item *model.CanvasItem, sourceColumnID string) {
	if item == nil {
		return
	}
	sourceColumnID = strings.TrimSpace(sourceColumnID)
	if sourceColumnID == "" {
		sourceColumnID = "label_name"
	}
	for i := range item.Rows {
		if item.Rows[i].DisplayNameLocked {
			continue
		}
		value := strings.TrimSpace(canvasRowColumnValue(item.Rows[i], sourceColumnID, item.Title))
		if value == "" {
			value = canvasRowOriginalHead(item.Rows[i], item.Title)
		}
		item.Rows[i] = canvasRowWithTreeDisplayName(item.Rows[i], value)
	}
}

func canvasPHgoLabel(row model.CanvasRow, fallback string) string {
	return phylo.FormatPHgoLabel(
		canvasRowColumnValue(row, "species", fallback),
		canvasRowColumnValue(row, "gene_id", fallback),
		canvasRowColumnValue(row, "label_name", fallback),
	)
}

func canvasYTLabel(row model.CanvasRow, fallback string) string {
	return phylo.FormatYTLabel(
		canvasRowColumnValue(row, "species", fallback),
		canvasRowColumnValue(row, "gene_id", fallback),
		canvasRowColumnValue(row, "label_name", fallback),
	)
}

func canvasYTV2Label(row model.CanvasRow, fallback string) string {
	return phylo.FormatYTV2Label(
		canvasRowColumnValue(row, "species", fallback),
		canvasRowColumnValue(row, "gene_id", fallback),
		canvasRowColumnValue(row, "label_name", fallback),
	)
}

func canvasKeywordGeneID(row model.KeywordResultRow) string {
	return strings.TrimSpace(firstNonEmptyText(row.GeneLocus, row.GeneIdentifier))
}

func promptAliasTextWithPinned(pin string, value string) string {
	aliases := make([]string, 0, 1+len(splitPromptAliasText(value)))
	if strings.TrimSpace(pin) != "" {
		aliases = append(aliases, strings.TrimSpace(pin))
	}
	aliases = append(aliases, splitPromptAliasText(value)...)
	return strings.Join(uniquePromptStrings(aliases), "; ")
}

func splitPromptAliasText(value string) []string {
	return uniquePromptStrings(strings.FieldsFunc(value, func(r rune) bool {
		switch r {
		case ';', ',', '|', '\n', '\r', '\t':
			return true
		default:
			return false
		}
	}))
}

func tableDisplayValueForColumn(columnID string, value string) string {
	value = strings.TrimSpace(value)
	if value == "" || !tableColumnIsAliasLike(columnID) {
		return value
	}
	return compactAliasTableValue(value, tableAliasDisplayLimit)
}

func tableColumnIsAliasLike(columnID string) bool {
	id := strings.ToLower(strings.TrimSpace(columnID))
	if id == "" {
		return false
	}
	switch id {
	case "alias", "aliases", "phgo_alias", "symbols", "synonyms", "uniprot_gene_names", "family_member_labels", "family_semantic_alias_tokens":
		return true
	}
	return strings.Contains(id, "alias")
}

func compactAliasTableValue(value string, limit int) string {
	aliases := splitPromptAliasText(value)
	if limit <= 0 || len(aliases) <= limit {
		return strings.TrimSpace(value)
	}
	return strings.Join(aliases[:limit], "; ") + "; ..."
}

func uniquePromptStrings(values []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		key := strings.ToLower(value)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, value)
	}
	return out
}

func buildBlastSelectionTable(rows []model.BlastResultRow) ([]tui.TableColumn, []tui.TableRow) {
	defs := blastDisplayColumns(rows)
	columns := make([]tui.TableColumn, 0, len(defs))
	for _, def := range defs {
		columns = append(columns, tui.TableColumn{
			ID:        def.ID,
			Header:    def.Header,
			Sortable:  def.Sortable,
			Reference: def.Reference,
			Help:      def.Help,
			MotifTotal: func() int {
				for _, row := range rows {
					if row.MotifCheckerEnabled {
						return len(motif.SplitList(row.PhgoMotifPatterns))
					}
				}
				return 0
			}(),
		})
	}
	tableRows := make([]tui.TableRow, 0, len(rows))
	for _, row := range rows {
		cells := make([]string, 0, len(defs))
		colors := make([]tcell.Color, 0, len(defs))
		for _, def := range defs {
			cells = append(cells, tableDisplayValueForColumn(def.ID, def.Value(row)))
			colors = append(colors, blastInterProComparisonColor(row, def.ID))
		}
		tableRows = append(tableRows, tui.TableRow{
			Cells:       cells,
			CellColors:  colors,
			Detail:      blastRowDetail(row),
			DetailPages: blastRowDetailPages(row),
		})
	}
	return columns, tableRows
}

func canvasDefaultFixedColumns() []model.CanvasColumn {
	return []model.CanvasColumn{
		{ID: "source_type", Header: "source type"},
		{ID: "head", Header: "head"},
		{ID: "species", Header: "species"},
		{ID: "label_name", Header: "label_name"},
		{ID: "gene_id", Header: "geneid"},
		{ID: "source_label_name", Header: "blast_labelname"},
		{ID: "source_gene_id", Header: "blast_geneid"},
		{ID: "display_name", Header: "displayname"},
	}
}

func canvasTableColumns(item model.CanvasItem) []model.CanvasColumn {
	columns := canvasDefaultFixedColumns()
	for _, column := range item.ActiveColumns {
		id := strings.TrimSpace(column.ID)
		if id == "" || strings.EqualFold(id, "label_name") {
			continue
		}
		header := strings.TrimSpace(column.Header)
		if header == "" {
			header = ColumnDetailLabel(id, ColumnDisplayOptions{})
		}
		columns = append(columns, model.CanvasColumn{ID: id, Header: header})
	}
	return columns
}

func buildCanvasSelectionTable(item model.CanvasItem) ([]tui.TableColumn, []tui.TableRow) {
	canvasColumns := canvasTableColumns(item)
	columns := make([]tui.TableColumn, 0, len(canvasColumns))
	for _, column := range canvasColumns {
		columns = append(columns, tui.TableColumn{ID: column.ID, Header: column.Header, Sortable: true})
	}
	rows := make([]tui.TableRow, 0, len(item.Rows))
	for _, row := range item.Rows {
		view := canvasSelectionRowView(row, item.Title)
		cells := make([]string, 0, len(canvasColumns))
		for _, column := range canvasColumns {
			cells = append(cells, tableDisplayValueForColumn(column.ID, canvasSelectionColumnValue(view, row, column.ID, item.Title)))
		}
		rows = append(rows, tui.TableRow{
			Cells:         cells,
			Detail:        view.Detail,
			DetailPages:   view.DetailPages,
			Selectable:    canvasRowHasSequence(row),
			SelectableSet: true,
		})
	}
	return columns, rows
}

func CanvasVisibleRowOrder(item model.CanvasItem, sortState tui.TableSort) []int {
	columns, rows := buildCanvasSelectionTable(item)
	if sortState.Column < -1 || sortState.Column >= len(columns) {
		sortState = tui.TableSort{Column: -1, Direction: tui.SortAscending}
	}
	if sortState.Column >= 0 && (sortState.Column >= len(columns) || !columns[sortState.Column].Sortable) {
		sortState = tui.TableSort{Column: -1, Direction: tui.SortAscending}
	}
	return tui.SortedTableRowOrder(rows, sortState)
}

func canvasSelectionColumnValue(view canvasSelectionView, row model.CanvasRow, columnID string, fallback string) string {
	switch strings.TrimSpace(columnID) {
	case "source_type":
		return view.SourceType
	case "head":
		return view.Head
	case "species":
		return view.Species
	case "label_name":
		return view.LabelName
	case "gene_id":
		return view.GeneID
	case "source_label_name":
		return view.SourceLabelName
	case "source_gene_id":
		return view.SourceGeneID
	case "display_name":
		return view.DisplayName
	default:
		return canvasRowColumnValue(row, columnID, fallback)
	}
}

type canvasSelectionView struct {
	SourceType      string
	Head            string
	Species         string
	LabelName       string
	GeneID          string
	SourceLabelName string
	SourceGeneID    string
	DisplayName     string
	Detail          string
	DetailPages     []tui.DetailPage
}

func canvasSelectionRowView(row model.CanvasRow, fallback string) canvasSelectionView {
	switch row.Kind {
	case model.CanvasKindFasta:
		if row.FASTA != nil {
			return canvasSelectionView{
				SourceType:      strings.TrimSpace(firstNonEmptyText(row.FASTA.SourceDatabase, string(model.CanvasKindFasta))),
				Head:            canvasFastaHead(*row.FASTA, fallback),
				Species:         strings.TrimSpace(row.FASTA.OrganismShort),
				LabelName:       strings.TrimSpace(row.FASTA.LabelName),
				GeneID:          strings.TrimSpace(row.FASTA.GeneID),
				SourceLabelName: strings.TrimSpace(row.FASTA.BlastSourceLabelName),
				SourceGeneID:    strings.TrimSpace(row.FASTA.BlastSourceGeneID),
				DisplayName:     canvasRowDisplayName(row, fallback),
				Detail:          firstNonEmptyText(canvasFastaDetail(*row.FASTA), blastRowDetail(canvasFastaRowAsBlastRow(*row.FASTA, fallback))),
				DetailPages:     canvasFastaDetailPages(*row.FASTA, fallback),
			}
		}
	case model.CanvasKindKeyword:
		if row.KeywordRow != nil {
			blastRow := canvasKeywordRowAsBlastRow(*row.KeywordRow, fallback)
			return canvasSelectionView{
				SourceType:  strings.TrimSpace(firstNonEmptyText(row.KeywordRow.SourceDatabase, string(model.CanvasKindKeyword))),
				Head:        strings.TrimSpace(firstNonEmptyText(row.KeywordRow.SequenceHeaderLabel, row.KeywordRow.ProteinID, row.KeywordRow.TranscriptID, row.KeywordRow.GeneIdentifier)),
				Species:     strings.TrimSpace(row.KeywordRow.Genome),
				LabelName:   strings.TrimSpace(row.KeywordRow.LabelName),
				GeneID:      canvasKeywordGeneID(*row.KeywordRow),
				DisplayName: canvasRowDisplayName(row, fallback),
				Detail:      blastRowDetail(blastRow),
				DetailPages: blastRowDetailPages(blastRow),
			}
		}
	case model.CanvasKindBlast:
		if row.BlastRow != nil {
			return canvasSelectionView{
				SourceType:      strings.TrimSpace(firstNonEmptyText(row.BlastRow.SourceDatabase, string(model.CanvasKindBlast))),
				Head:            strings.TrimSpace(firstNonEmptyText(row.BlastRow.SubjectID, row.BlastRow.Protein, row.BlastRow.SequenceID)),
				Species:         strings.TrimSpace(row.BlastRow.Species),
				LabelName:       strings.TrimSpace(row.BlastRow.LabelName),
				GeneID:          strings.TrimSpace(firstNonEmptyText(row.BlastRow.SequenceID, row.BlastRow.TranscriptID, row.BlastRow.SubjectID, row.BlastRow.Protein)),
				SourceLabelName: strings.TrimSpace(row.BlastRow.BlastLabelName),
				SourceGeneID:    strings.TrimSpace(row.BlastRow.BlastGeneID),
				DisplayName:     canvasRowDisplayName(row, fallback),
				Detail:          blastRowDetail(*row.BlastRow),
				DetailPages:     blastRowDetailPages(*row.BlastRow),
			}
		}
	}
	return canvasSelectionView{SourceType: string(row.Kind), DisplayName: canvasRowDisplayName(row, fallback)}
}

func canvasRowHasSequence(row model.CanvasRow) bool {
	if row.SequenceReady != nil {
		return *row.SequenceReady
	}
	switch row.Kind {
	case model.CanvasKindFasta:
		return row.FASTA != nil && strings.TrimSpace(firstNonEmptyText(row.FASTA.Sequence, row.FASTA.ProteinSequence, row.FASTA.NucleotideSequence)) != ""
	case model.CanvasKindKeyword:
		if row.KeywordRow == nil {
			return false
		}
		return strings.TrimSpace(firstNonEmptyText(row.KeywordRow.SequenceID, row.KeywordRow.ProteinID, row.KeywordRow.TranscriptID)) != ""
	case model.CanvasKindBlast:
		if row.BlastRow == nil {
			return false
		}
		return strings.TrimSpace(firstNonEmptyText(row.BlastRow.SequenceID, row.BlastRow.Protein, row.BlastRow.TranscriptID, row.BlastRow.SubjectID)) != ""
	default:
		return false
	}
}

func canvasOptionalRowNumberText(value int, ok bool) string {
	if !ok || value <= 0 {
		return ""
	}
	return fmt.Sprintf("%d", value)
}

func canvasFastaHead(source model.QuerySequenceSource, fallback string) string {
	if label := strings.TrimSpace(source.Annotation); label != "" {
		return strings.TrimSpace(strings.TrimPrefix(label, ">"))
	}
	if label := strings.TrimSpace(source.PreferredSequenceID); label != "" {
		return label
	}
	if label := strings.TrimSpace(source.ProteinID); label != "" {
		return label
	}
	if label := strings.TrimSpace(source.TranscriptID); label != "" {
		return label
	}
	if label := strings.TrimSpace(source.GeneID); label != "" {
		return label
	}
	if label := strings.TrimSpace(source.LabelName); label != "" {
		return label
	}
	return strings.TrimSpace(fallback)
}

func canvasFastaDetail(source model.QuerySequenceSource) string {
	parts := make([]string, 0, 4)
	if value := strings.TrimSpace(source.Annotation); value != "" {
		parts = append(parts, value)
	}
	if value := strings.TrimSpace(source.GeneID); value != "" {
		parts = append(parts, "gene "+value)
	}
	if value := strings.TrimSpace(source.TranscriptID); value != "" {
		parts = append(parts, "transcript "+value)
	}
	if value := strings.TrimSpace(source.ProteinID); value != "" {
		parts = append(parts, "protein "+value)
	}
	return strings.Join(parts, " | ")
}

func canvasFastaSequence(source model.QuerySequenceSource) string {
	return strings.TrimSpace(firstNonEmptyText(source.Sequence, source.ProteinSequence, source.NucleotideSequence))
}

func canvasFastaDetailFASTA(source model.QuerySequenceSource, fallback string) string {
	sequence := canvasFastaSequence(source)
	if sequence == "" {
		return ""
	}
	header := strings.TrimSpace(source.Annotation)
	header = strings.TrimSpace(strings.TrimPrefix(header, ">"))
	if header == "" {
		header = strings.TrimSpace(firstNonEmptyText(source.PreferredSequenceID, source.ProteinID, source.TranscriptID, source.GeneID, source.LabelName, fallback))
	}
	if header == "" {
		header = "sequence"
	}
	return ">" + header + "\n" + sequence
}

func canvasFastaDetailPages(source model.QuerySequenceSource, fallback string) []tui.DetailPage {
	blastRow := canvasFastaRowAsBlastRow(source, fallback)
	pages := blastRowDetailPages(blastRow)
	if fasta := canvasFastaDetailFASTA(source, fallback); fasta != "" && len(pages) > 0 {
		pages[len(pages)-1] = tui.DetailPage{Title: "FASTA", Items: []tui.DetailItem{detailFASTALoadedItem(fasta)}}
	}
	return pages
}

func firstFastaHeaderToken(value string) string {
	fields := strings.Fields(strings.TrimSpace(value))
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func (p *Prompter) SelectCanvas(initial []model.CanvasItem, currentItem int, nextNumericID int, title string, backTarget error) (CanvasSelection, error) {
	items := cloneCanvasItems(initial)
	if nextNumericID <= 0 {
		nextNumericID = 1
	}
	if len(items) == 0 {
		items = nil
	}
	views := func() []tui.BlastRunItem {
		return canvasViewsFromItems(items)
	}
	for {
		viewItems := views()
		stateKey := "canvas:" + strings.TrimSpace(title)
		treeSettings := phylo.DefaultTreeSettings()
		if stored, ok := p.canvasTreeStates[stateKey]; ok {
			treeSettings.DisplayNameSource = stored.DisplayNameSource
			treeSettings.ConversionTarget = phylo.ConversionTarget(stored.ConversionTarget)
			treeSettings.ConversionSkipUnselect = stored.ConversionSkipUnselect
			treeSettings.AlignmentMethod = phylo.AlignmentMethod(stored.AlignmentMethod)
			treeSettings.AlignmentParams = cloneStringMap(stored.AlignmentParams)
			treeSettings.TreeMethod = phylo.TreeMethod(stored.TreeMethod)
			treeSettings.TreeParams = cloneStringMap(stored.TreeParams)
		}
		result, err := tui.RunCanvasPage(tui.CanvasPage{
			Path:          p.tuiPath("Startup", "Explore", "Canvas"),
			Title:         "Canvas",
			Description:   "Review the canvas list on the left and edit the selected canvas table on the right.",
			Items:         viewItems,
			CurrentItem:   currentItem,
			NextNumericID: nextNumericID,
			AllowBack:     true,
			AllowHome:     p.allowHome(true),
			ConfirmText:   tui.ButtonView,
			GenerateText:  tui.ButtonExport,
			ExtraActions: []tui.Action{
				{Value: "add_item", Label: "Add canvas", Shortcut: "Ctrl+D", ListOnly: true, LeftPrimary: true},
				{Value: "delete_item", Label: "Delete canvas", Shortcut: "Del", ListOnly: true, RequiresItems: true, LeftPrimary: true},
				{Value: "rename_item", Label: "Rename canvas", Shortcut: "F2", ListOnly: true, RequiresItems: true, LeftPrimary: true},
				{Value: "add_rows", Label: "Add row", Shortcut: "Ctrl+D", TableOnly: true, RequiresItems: true, LeftPrimary: true},
				{Value: "delete_rows", Label: "Delete row", Shortcut: "Del", TableOnly: true, RequiresItems: true, LeftPrimary: true},
				{Value: "rename_row", Label: "Rename", Shortcut: "F2", TableOnly: true, RequiresItems: true, LeftPrimary: true},
				{Value: "refresh_tree", Label: "Refresh tree", Shortcut: "Ctrl+R", RequiresItems: true, Primary: true, LeftPrimary: true},
				{Value: "open_tree_viewer", Label: "Open preview", Shortcut: tui.ShortcutPreview, RequiresItems: true, Primary: true, LeftPrimary: true},
			},
			State:         p.blastRunStates[stateKey],
			AliasColumnID: "label_name",
			TreePanel:     buildCanvasTreePanel(viewItems, items, treeSettings, p.canvasTreeStates[stateKey], p.canvasTreePreviewAvailable()),
			LoadAliases: func(runIndex int, rowIndex int) tui.RowAliasChoices {
				if runIndex < 0 || runIndex >= len(items) || rowIndex < 0 || rowIndex >= len(items[runIndex].Rows) {
					return tui.RowAliasChoices{}
				}
				return canvasRowAliasChoices(items[runIndex].Rows[rowIndex])
			},
			ApplyAlias: func(runIndex int, rowIndex int, alias string) (tui.TableRow, error) {
				alias = strings.TrimSpace(alias)
				if alias == "" {
					return tui.TableRow{}, fmt.Errorf("alias labelname cannot be empty")
				}
				if runIndex < 0 || runIndex >= len(items) || rowIndex < 0 || rowIndex >= len(items[runIndex].Rows) {
					return tui.TableRow{}, fmt.Errorf("no canvas row is selected")
				}
				row := canvasRowWithSelectedAlias(items[runIndex].Rows[rowIndex], alias)
				items[runIndex].Rows[rowIndex] = row
				_, refreshedRows := buildCanvasSelectionTable(items[runIndex])
				if rowIndex >= len(refreshedRows) {
					return tui.TableRow{}, fmt.Errorf("updated canvas row is unavailable")
				}
				return refreshedRows[rowIndex], nil
			},
			ApplyCellEdit: func(runIndex int, rowIndex int, columnID string, value string) (tui.TableRow, error) {
				columnID = strings.TrimSpace(columnID)
				if !strings.EqualFold(columnID, "display_name") {
					return tui.TableRow{}, fmt.Errorf("%s is not editable in Canvas", columnID)
				}
				if runIndex < 0 || runIndex >= len(items) || rowIndex < 0 || rowIndex >= len(items[runIndex].Rows) {
					return tui.TableRow{}, fmt.Errorf("no canvas row is selected")
				}
				items[runIndex].Rows[rowIndex] = canvasRowWithDisplayName(items[runIndex].Rows[rowIndex], value)
				_, refreshedRows := buildCanvasSelectionTable(items[runIndex])
				if rowIndex >= len(refreshedRows) {
					return tui.TableRow{}, fmt.Errorf("updated canvas row is unavailable")
				}
				return refreshedRows[rowIndex], nil
			},
			ApplyTreeDisplayNameSource: func(sourceColumnID string) []tui.BlastRunItem {
				for i := range items {
					applyCanvasDisplayNameSource(&items[i], sourceColumnID)
				}
				nextView := make([]tui.BlastRunItem, 0, len(items))
				for itemIndex := range items {
					item := &items[itemIndex]
					columns, rows := buildCanvasSelectionTable(*item)
					selected := append([]bool(nil), item.Selected...)
					if len(selected) != len(item.Rows) {
						selected = make([]bool, len(item.Rows))
						for i := range selected {
							selected[i] = true
						}
					}
					for i, row := range item.Rows {
						if i < len(selected) && !canvasRowHasSequence(row) {
							selected[i] = false
						}
					}
					item.Selected = append([]bool(nil), selected...)
					item.Subtitle = canvasItemSelectionSummary(len(item.Rows), selected)
					nextView = append(nextView, tui.BlastRunItem{
						Label:       firstNonEmptyText(strings.TrimSpace(item.Title), "Canvas item"),
						AltLabel:    "",
						Description: item.Subtitle,
						Columns:     columns,
						Rows:        rows,
						RowNumbers:  canvasItemRowNumbers(*item),
						Selected:    selected,
						MSAFlags:    append([]bool(nil), item.MSAFlags...),
					})
				}
				return nextView
			},
			SetExternalSelectionUpdater: func(update func(selected [][]bool, msaFlags [][]bool)) {
				p.canvasExternalUpdateMu.Lock()
				if update == nil {
					p.canvasExternalUpdate = nil
				} else {
					p.canvasExternalUpdate = func(selected [][]bool, msaFlags [][]bool) {
						update(cloneBoolMatrixPrompt(selected), cloneBoolMatrixPrompt(msaFlags))
					}
				}
				p.canvasExternalUpdateMu.Unlock()
			},
			ExternalSelectionApplied: func(selected [][]bool, msaFlags [][]bool) {
				applyCanvasSelectionMasks(items, selected, msaFlags)
			},
			SetExternalRefreshUpdater: func(update func(refreshing bool, message string)) {
				p.canvasExternalUpdateMu.Lock()
				if update == nil {
					p.canvasExternalRefresh = nil
				} else {
					p.canvasExternalRefresh = func(refreshing bool, message string) {
						update(refreshing, strings.TrimSpace(message))
					}
				}
				p.canvasExternalUpdateMu.Unlock()
			},
			TreePanelChanged: func(state tui.CanvasTreePanelState, opened bool) {
				if p.canvasTreePanelChanged != nil {
					p.canvasTreePanelChanged(state, opened)
				}
			},
			LoadDetail: func(ctx context.Context, runIndex int, rowIndex int, pageIndex int, itemIndex int) (tui.DetailItem, bool, error) {
				p.detailLoadMu.Lock()
				defer p.detailLoadMu.Unlock()
				if runIndex < 0 || runIndex >= len(items) || rowIndex < 0 || rowIndex >= len(items[runIndex].Rows) {
					return tui.DetailItem{}, false, nil
				}
				row := items[runIndex].Rows[rowIndex]
				if !detailPageIsFASTA(pageIndex, itemIndex, len(canvasSelectionRowView(row, items[runIndex].Title).DetailPages)) {
					return tui.DetailItem{}, false, nil
				}
				switch row.Kind {
				case model.CanvasKindFasta:
					if row.FASTA == nil {
						return tui.DetailItem{}, false, nil
					}
					if fasta := canvasFastaDetailFASTA(*row.FASTA, items[runIndex].Title); fasta != "" {
						return detailFASTALoadedItem(fasta), true, nil
					}
					return tui.DetailItem{
						Label:       "FASTA",
						Value:       "This canvas row has no stored sequence payload.",
						ActionLabel: "Click here",
						ActionHint:  "or press Enter to retry",
						ActionKey:   "Enter",
					}, true, nil
				case model.CanvasKindKeyword:
					if row.KeywordRow == nil {
						return tui.DetailItem{}, false, nil
					}
					if fasta := canvasKeywordStoredDetailFASTA(row); fasta != "" {
						return detailFASTALoadedItem(fasta), true, nil
					}
					cacheKey := keywordDetailFASTACacheKey(*row.KeywordRow)
					if cached := strings.TrimSpace(p.detailFASTACache[cacheKey]); cached != "" {
						return detailFASTALoadedItem(cached), true, nil
					}
					if p.loadKeywordFASTA == nil {
						return tui.DetailItem{
							Label:       "FASTA",
							Value:       "Sequence loading is unavailable in this context.",
							ActionLabel: "Click here",
							ActionHint:  "or press Enter to retry",
							ActionKey:   "Enter",
						}, true, nil
					}
					sequence, err := p.loadKeywordFASTA(ctx, *row.KeywordRow)
					if err != nil {
						return detailFASTAUnavailableItem(err), true, nil
					}
					p.detailFASTACache[cacheKey] = strings.TrimSpace(sequence)
					return detailFASTALoadedItem(sequence), true, nil
				case model.CanvasKindBlast:
					if row.BlastRow == nil {
						return tui.DetailItem{}, false, nil
					}
					if fasta := canvasBlastStoredDetailFASTA(row); fasta != "" {
						return detailFASTALoadedItem(fasta), true, nil
					}
					cacheKey := blastDetailFASTACacheKey(*row.BlastRow)
					if cached := strings.TrimSpace(p.detailFASTACache[cacheKey]); cached != "" {
						return detailFASTALoadedItem(cached), true, nil
					}
					if p.loadBlastFASTA == nil {
						return tui.DetailItem{
							Label:       "FASTA",
							Value:       "Sequence loading is unavailable in this context.",
							ActionLabel: "Click here",
							ActionHint:  "or press Enter to retry",
							ActionKey:   "Enter",
						}, true, nil
					}
					sequence, err := p.loadBlastFASTA(ctx, *row.BlastRow)
					if err != nil {
						return detailFASTAUnavailableItem(err), true, nil
					}
					p.detailFASTACache[cacheKey] = strings.TrimSpace(sequence)
					return detailFASTALoadedItem(sequence), true, nil
				default:
					return tui.DetailItem{}, false, nil
				}
			},
		})
		if err != nil {
			return CanvasSelection{}, err
		}
		p.blastRunStates[stateKey] = result.State
		p.canvasTreeStates[stateKey] = result.TreePanel
		if navErr := tuiNavError(result.Nav, backTarget); navErr != nil {
			return CanvasSelection{}, navErr
		}
		for i := range items {
			if i >= len(result.SelectedByRun) {
				continue
			}
			items[i].Selected = append([]bool(nil), result.SelectedByRun[i]...)
			if i < len(result.MSAFlagsByRun) && len(result.MSAFlagsByRun[i]) == len(items[i].Rows) {
				items[i].MSAFlags = append([]bool(nil), result.MSAFlagsByRun[i]...)
			}
			items[i].Subtitle = canvasItemSelectionSummary(len(items[i].Rows), items[i].Selected)
		}
		return CanvasSelection{
			Items:         items,
			CurrentItem:   result.RunIndex,
			NextNumericID: nextNumericID,
			GenerateFile:  result.GenerateFile || result.DoneAll,
			Action:        result.Action,
			ActionRow:     result.ActionRow,
			MSAFlagsByRun: cloneBoolMatrixPrompt(result.MSAFlagsByRun),
			TreeSettings:  treeSettingsFromPanel(result.TreePanel),
			TreePanel:     result.TreePanel,
		}, nil
	}
}

func canvasViewsFromItems(items []model.CanvasItem) []tui.BlastRunItem {
	out := make([]tui.BlastRunItem, 0, len(items))
	for itemIndex := range items {
		item := items[itemIndex]
		columns, rows := buildCanvasSelectionTable(item)
		selected := append([]bool(nil), item.Selected...)
		if len(selected) != len(item.Rows) {
			selected = make([]bool, len(item.Rows))
			for i := range selected {
				selected[i] = true
			}
		}
		for i, row := range item.Rows {
			if i < len(selected) && !canvasRowHasSequence(row) {
				selected[i] = false
			}
		}
		item.Selected = append([]bool(nil), selected...)
		item.Subtitle = canvasItemSelectionSummary(len(item.Rows), selected)
		out = append(out, tui.BlastRunItem{
			Label:       firstNonEmptyText(strings.TrimSpace(item.Title), "Canvas item"),
			AltLabel:    "",
			Description: item.Subtitle,
			Columns:     columns,
			Rows:        rows,
			RowNumbers:  canvasItemRowNumbers(item),
			Selected:    selected,
			MSAFlags:    append([]bool(nil), item.MSAFlags...),
		})
	}
	return out
}

func applyCanvasSelectionMasks(items []model.CanvasItem, selected [][]bool, msaFlags [][]bool) {
	for i := range items {
		if i < len(selected) && len(selected[i]) == len(items[i].Rows) {
			items[i].Selected = append([]bool(nil), selected[i]...)
			items[i].Subtitle = canvasItemSelectionSummary(len(items[i].Rows), items[i].Selected)
		}
		if i < len(msaFlags) && len(msaFlags[i]) == len(items[i].Rows) {
			items[i].MSAFlags = append([]bool(nil), msaFlags[i]...)
		}
	}
}

func canvasKeywordStoredDetailFASTA(row model.CanvasRow) string {
	if row.KeywordRow == nil {
		return ""
	}
	if row.SequenceData != nil && strings.TrimSpace(row.SequenceData.Sequence) != "" {
		header := firstNonEmptyText(strings.TrimSpace(row.SequenceData.OriginalHeader), keywordDetailFASTAHeader(*row.KeywordRow))
		return formatInlineDetailFASTA(header, row.SequenceData.Sequence)
	}
	return keywordInlineDetailFASTA(*row.KeywordRow)
}

func canvasBlastStoredDetailFASTA(row model.CanvasRow) string {
	if row.BlastRow == nil || row.SequenceData == nil || strings.TrimSpace(row.SequenceData.Sequence) == "" {
		return ""
	}
	header := strings.TrimSpace(row.SequenceData.OriginalHeader)
	if header == "" {
		header = ">" + strings.TrimSpace(firstNonEmptyText(row.BlastRow.Protein, row.BlastRow.SequenceID, row.BlastRow.TranscriptID, row.BlastRow.SubjectID, "sequence"))
	}
	return formatInlineDetailFASTA(header, row.SequenceData.Sequence)
}

func (p *Prompter) canvasTreePreviewAvailable() bool {
	if p == nil || p.canvasTreePreviewReady == nil {
		return false
	}
	return p.canvasTreePreviewReady()
}

func buildCanvasTreePanel(items []tui.BlastRunItem, canvasItems []model.CanvasItem, settings phylo.TreeSettings, state tui.CanvasTreePanelState, previewAvailable ...bool) tui.CanvasTreePanel {
	inferencePrograms := []tui.Choice{
		{Value: string(phylo.InferenceProgramMega), Label: "MEGA 12.1 + PHgo runtime v20261210"},
		{Value: string(phylo.InferenceProgramIQTree3), Label: "IQ-TREE 3 (official iqtree3 release)"},
	}
	displayNames := make([]tui.Choice, 0, 16)
	if len(items) > 0 || len(canvasItems) > 0 {
		for _, column := range canvasDefaultFixedColumns() {
			id := strings.TrimSpace(column.ID)
			if id == "" || strings.EqualFold(id, "display_name") || strings.EqualFold(id, "source_row") {
				continue
			}
			displayNames = append(displayNames, tui.Choice{Value: id, Label: firstNonEmptyText(strings.TrimSpace(column.Header), id)})
		}
		displayNames = append(displayNames, tui.Choice{Value: phylo.PHgoDisplayNameSource, Label: "PHgo label format"})
		displayNames = append(displayNames, tui.Choice{Value: phylo.PHgoLiteDisplayNameSource, Label: "PHgo Lite label format"})
		displayNames = append(displayNames, tui.Choice{Value: phylo.YTDisplayNameSource, Label: "YT label format"})
		displayNames = append(displayNames, tui.Choice{Value: phylo.YTV2DisplayNameSource, Label: "YT v2 label format"})
	}
	if len(displayNames) == 0 {
		displayNames = append(displayNames, tui.Choice{Value: phylo.DefaultDisplayNameSource, Label: "PHgo Lite label format"})
	}
	inputSequenceKind := canvasTreePanelSequenceKind(canvasItems)
	if strings.TrimSpace(state.InferenceProgram) != "" {
		settings.InferenceProgram = phylo.InferenceProgram(state.InferenceProgram)
	}
	settings = treeSettingsWithPanelConversionState(settings, state)
	sequenceKind := canvasTreeTargetSequenceKind(settings)
	settings = phylo.NormalizeTreeSettingsForKind(settings, sequenceKind)
	alignmentByTarget := map[string][]tui.CanvasTreeMethod{
		string(phylo.ConversionTargetProtein): canvasTreeAlignmentMethodsForKind(phylo.SequenceProtein, settings.AlignmentParams),
		string(phylo.ConversionTargetDNA):     canvasTreeAlignmentMethodsForKind(phylo.SequenceNucleotide, settings.AlignmentParams),
	}
	treeByProgramTarget := map[string]map[string][]tui.CanvasTreeMethod{
		string(phylo.InferenceProgramMega): {
			string(phylo.ConversionTargetProtein): canvasTreeTreeMethodsForKindAndProgram(phylo.SequenceProtein, phylo.InferenceProgramMega, settings.TreeParams),
			string(phylo.ConversionTargetDNA):     canvasTreeTreeMethodsForKindAndProgram(phylo.SequenceNucleotide, phylo.InferenceProgramMega, settings.TreeParams),
		},
		string(phylo.InferenceProgramIQTree3): {
			string(phylo.ConversionTargetProtein): canvasTreeTreeMethodsForKindAndProgram(phylo.SequenceProtein, phylo.InferenceProgramIQTree3, settings.TreeParams),
			string(phylo.ConversionTargetDNA):     canvasTreeTreeMethodsForKindAndProgram(phylo.SequenceNucleotide, phylo.InferenceProgramIQTree3, settings.TreeParams),
		},
	}
	treeByTarget := treeByProgramTarget[string(settings.InferenceProgram)]
	alignmentMethods := alignmentByTarget[string(settings.ConversionTarget)]
	treeMethods := treeByTarget[string(settings.ConversionTarget)]
	hadPanelState := state.EnabledEver || state.Expanded || state.Focused || state.CurrentControl != 0 ||
		strings.TrimSpace(state.InferenceProgram) != "" ||
		strings.TrimSpace(state.DisplayNameSource) != "" ||
		strings.TrimSpace(state.ConversionTarget) != "" ||
		strings.TrimSpace(state.AlignmentMethod) != "" ||
		strings.TrimSpace(state.TreeMethod) != "" ||
		len(state.AlignmentParams) > 0 ||
		len(state.TreeParams) > 0
	if state.DisplayNameSource == "" {
		state.DisplayNameSource = settings.DisplayNameSource
	}
	if strings.TrimSpace(state.InferenceProgram) == "" {
		state.InferenceProgram = string(settings.InferenceProgram)
	}
	if strings.TrimSpace(state.ConversionTarget) == "" {
		state.ConversionTarget = string(settings.ConversionTarget)
	}
	if !hadPanelState {
		state.ConversionSkipUnselect = settings.ConversionSkipUnselect
	}
	if state.AlignmentMethod == "" || !canvasTreeMethodIDAvailable(alignmentMethods, state.AlignmentMethod) {
		state.AlignmentMethod = string(settings.AlignmentMethod)
		if !canvasTreeMethodIDAvailable(alignmentMethods, state.AlignmentMethod) && len(alignmentMethods) > 0 {
			state.AlignmentMethod = strings.TrimSpace(alignmentMethods[0].ID)
		}
	}
	if state.TreeMethod == "" || !canvasTreeMethodIDAvailable(treeMethods, state.TreeMethod) {
		state.TreeMethod = string(settings.TreeMethod)
		if !canvasTreeMethodIDAvailable(treeMethods, state.TreeMethod) && len(treeMethods) > 0 {
			state.TreeMethod = strings.TrimSpace(treeMethods[0].ID)
		}
	}
	if state.AlignmentParams == nil {
		state.AlignmentParams = cloneStringMap(settings.AlignmentParams)
	}
	if state.TreeParams == nil {
		state.TreeParams = cloneStringMap(settings.TreeParams)
	}
	treeDefaults := map[string]map[string]string{}
	for _, program := range []phylo.InferenceProgram{phylo.InferenceProgramMega, phylo.InferenceProgramIQTree3} {
		for _, kind := range []phylo.SequenceKind{phylo.SequenceProtein, phylo.SequenceNucleotide} {
			for _, def := range phylo.TreeDefinitionsForKindAndProgram(kind, program) {
				treeDefaults[def.ID] = phylo.DefaultParams(def)
			}
		}
	}
	extraPages := canvasTreeIQTreeExtraPages(sequenceKind, settings.InferenceProgram, state.TreeParams)
	state.EnabledEver = state.EnabledEver || len(items) > 0
	hasPreview := len(previewAvailable) > 0 && previewAvailable[0]
	return tui.CanvasTreePanel{
		Available:           len(items) > 0,
		PreviewAvailable:    hasPreview,
		State:               state,
		InferencePrograms:   inferencePrograms,
		DisplayNameSources:  displayNames,
		AlignmentMethods:    alignmentMethods,
		TreeMethods:         treeMethods,
		AlignmentByTarget:   alignmentByTarget,
		TreeByTarget:        treeByTarget,
		TreeByProgramTarget: treeByProgramTarget,
		TreeDefaultParams:   treeDefaults,
		ExtraTreePages:      extraPages,
		Status:              canvasTreePanelStatus(inputSequenceKind, sequenceKind, settings.InferenceProgram),
	}
}

func treeSettingsWithPanelConversionState(settings phylo.TreeSettings, state tui.CanvasTreePanelState) phylo.TreeSettings {
	settings = phylo.NormalizeTreeSettings(settings)
	if strings.TrimSpace(state.InferenceProgram) != "" {
		settings.InferenceProgram = phylo.InferenceProgram(strings.TrimSpace(state.InferenceProgram))
	}
	if strings.TrimSpace(state.ConversionTarget) != "" {
		settings.ConversionTarget = phylo.ConversionTarget(strings.TrimSpace(state.ConversionTarget))
	}
	settings.ConversionSkipUnselect = state.ConversionSkipUnselect
	return phylo.NormalizeTreeSettings(settings)
}

func canvasTreeTargetSequenceKind(settings phylo.TreeSettings) phylo.SequenceKind {
	settings = phylo.NormalizeTreeSettings(settings)
	if settings.ConversionTarget == phylo.ConversionTargetDNA {
		return phylo.SequenceNucleotide
	}
	return phylo.SequenceProtein
}

func canvasTreeAlignmentMethodsForKind(kind phylo.SequenceKind, params map[string]string) []tui.CanvasTreeMethod {
	defs := phylo.AlignmentDefinitionsForKind(kind)
	methods := make([]tui.CanvasTreeMethod, 0, len(defs))
	for _, def := range defs {
		current := map[string]string(nil)
		if paramsApplyToMethod(def, params) {
			current = params
		}
		methods = append(methods, canvasTreeMethodFromDefinition(def, current))
	}
	return methods
}

func canvasTreeTreeMethodsForKindAndProgram(kind phylo.SequenceKind, program phylo.InferenceProgram, params map[string]string) []tui.CanvasTreeMethod {
	defs := phylo.TreeDefinitionsForKindAndProgram(kind, program)
	methods := make([]tui.CanvasTreeMethod, 0, len(defs))
	for _, def := range defs {
		current := map[string]string(nil)
		if paramsApplyToMethod(def, params) {
			current = params
		}
		if phylo.NormalizeInferenceProgram(program) == phylo.InferenceProgramIQTree3 {
			groups := phylo.IQTreeParameterGroups(kind)
			if len(groups) > 0 {
				def.Parameters = append([]phylo.ParameterDefinition(nil), groups[0].Parameters...)
			}
		}
		methods = append(methods, canvasTreeMethodFromDefinition(def, current))
	}
	return methods
}

func canvasTreeIQTreeExtraPages(kind phylo.SequenceKind, program phylo.InferenceProgram, params map[string]string) []tui.CanvasTreeSettingsPage {
	if phylo.NormalizeInferenceProgram(program) != phylo.InferenceProgramIQTree3 {
		return nil
	}
	groups := phylo.IQTreeParameterGroups(kind)
	if len(groups) <= 1 {
		return nil
	}
	pages := make([]tui.CanvasTreeSettingsPage, 0, len(groups)-1)
	for _, group := range groups[1:] {
		converted := make([]tui.CanvasTreeParameter, 0, len(group.Parameters))
		for _, param := range group.Parameters {
			value := param.Default
			if stored, ok := params[param.ID]; ok {
				value = stored
			}
			converted = append(converted, tui.CanvasTreeParameter{ID: param.ID, Label: param.Label, Kind: string(param.Kind), Value: value, Default: param.Default, Options: append([]string(nil), param.Options...), ReadOnly: param.ReadOnly, Section: param.Kind == phylo.ParameterSection, Min: param.Min, Max: param.Max, Increment: param.Increment, Precision: param.Precision})
		}
		pages = append(pages, tui.CanvasTreeSettingsPage{ID: group.ID, Title: group.Label, Parameters: converted})
	}
	return pages
}

func canvasTreePanelStatus(inputKind phylo.SequenceKind, targetKind phylo.SequenceKind, program phylo.InferenceProgram) string {
	target := "protein"
	if targetKind == phylo.SequenceNucleotide {
		target = "DNA"
	}
	if phylo.NormalizeInferenceProgram(program) == phylo.InferenceProgramIQTree3 {
		return fmt.Sprintf("MEGA 12.1 prepares the %s alignment; IQ-TREE 3 performs tree inference and returns its full model/search audit to Reactree.", target)
	}
	switch inputKind {
	case phylo.SequenceNucleotide:
		return fmt.Sprintf("mega-phgo-runtime will prepare %s tree input from selected nucleotide rows; Reactree consumes generated artifacts.", target)
	case phylo.SequenceProtein:
		return fmt.Sprintf("mega-phgo-runtime will prepare %s tree input from selected protein rows; Reactree consumes generated artifacts.", target)
	default:
		return fmt.Sprintf("mega-phgo-runtime receives selected rows in %s mode; any sequence/data errors come back from MEGA before Reactree preview.", target)
	}
}

func canvasTreeMethodIDAvailable(methods []tui.CanvasTreeMethod, id string) bool {
	id = strings.TrimSpace(id)
	if id == "" {
		return false
	}
	for _, method := range methods {
		if strings.EqualFold(strings.TrimSpace(method.ID), id) {
			return true
		}
	}
	return false
}

func paramsApplyToMethod(def phylo.MethodDefinition, params map[string]string) bool {
	if len(params) == 0 {
		return false
	}
	valid := make(map[string]bool, len(def.Parameters))
	for _, param := range def.Parameters {
		if param.Kind == phylo.ParameterSection || param.ReadOnly || strings.TrimSpace(param.ID) == "" {
			continue
		}
		valid[param.ID] = true
	}
	for key := range params {
		if !valid[strings.TrimSpace(key)] {
			return false
		}
	}
	for _, param := range def.Parameters {
		if param.Kind == phylo.ParameterSection || param.ReadOnly || strings.TrimSpace(param.ID) == "" || len(param.Options) == 0 {
			continue
		}
		value, ok := params[param.ID]
		if !ok {
			continue
		}
		if !canvasTreeParamOptionAllowed(param.Options, value) {
			return false
		}
	}
	return true
}

func canvasTreeParamOptionAllowed(options []string, value string) bool {
	value = strings.TrimSpace(value)
	for _, option := range options {
		if strings.EqualFold(strings.TrimSpace(option), value) {
			return true
		}
	}
	return false
}

func canvasTreePanelSequenceKind(items []model.CanvasItem) phylo.SequenceKind {
	kind := phylo.SequenceUnknown
	for _, item := range items {
		selected := normalizePromptCanvasSelection(item.Selected, len(item.Rows))
		for i, row := range item.Rows {
			if i >= len(selected) || !selected[i] || !canvasRowHasSequence(row) {
				continue
			}
			rowKind := canvasTreeRowSequenceKind(row)
			if rowKind == phylo.SequenceUnknown {
				continue
			}
			if kind == phylo.SequenceUnknown {
				kind = rowKind
				continue
			}
			if kind != rowKind {
				return phylo.SequenceUnknown
			}
		}
	}
	return kind
}

func normalizePromptCanvasSelection(selected []bool, size int) []bool {
	if size <= 0 {
		return nil
	}
	if len(selected) == size {
		return append([]bool(nil), selected...)
	}
	out := make([]bool, size)
	copy(out, selected)
	return out
}

func canvasTreeRowSequenceKind(row model.CanvasRow) phylo.SequenceKind {
	switch row.Kind {
	case model.CanvasKindFasta:
		if row.FASTA == nil {
			return phylo.SequenceUnknown
		}
		if row.FASTA.SequenceKind == model.SequenceDNA {
			return phylo.SequenceNucleotide
		}
		if row.FASTA.SequenceKind == model.SequenceProtein {
			return phylo.SequenceProtein
		}
		return phylo.SequenceUnknown
	case model.CanvasKindKeyword, model.CanvasKindBlast:
		return phylo.SequenceProtein
	default:
		return phylo.SequenceUnknown
	}
}

func canvasTreeMethodFromDefinition(def phylo.MethodDefinition, current map[string]string) tui.CanvasTreeMethod {
	params := make([]tui.CanvasTreeParameter, 0, len(def.Parameters))
	for _, param := range def.Parameters {
		value := param.Default
		if current != nil {
			if stored, ok := current[param.ID]; ok {
				value = stored
			}
		}
		params = append(params, tui.CanvasTreeParameter{
			ID:        param.ID,
			Label:     param.Label,
			Kind:      string(param.Kind),
			Value:     value,
			Default:   param.Default,
			Options:   append([]string(nil), param.Options...),
			ReadOnly:  param.ReadOnly,
			Section:   param.Kind == phylo.ParameterSection,
			Min:       param.Min,
			Max:       param.Max,
			Increment: param.Increment,
			Precision: param.Precision,
		})
	}
	return tui.CanvasTreeMethod{ID: def.ID, Label: def.Label, Parameters: params}
}

func treeSettingsFromPanel(panel tui.CanvasTreePanelState) phylo.TreeSettings {
	return phylo.NormalizeTreeSettings(phylo.TreeSettings{
		InferenceProgram:       phylo.InferenceProgram(strings.TrimSpace(panel.InferenceProgram)),
		DisplayNameSource:      strings.TrimSpace(panel.DisplayNameSource),
		ConversionTarget:       phylo.ConversionTarget(strings.TrimSpace(panel.ConversionTarget)),
		ConversionSkipUnselect: panel.ConversionSkipUnselect,
		AlignmentMethod:        phylo.AlignmentMethod(strings.TrimSpace(panel.AlignmentMethod)),
		AlignmentParams:        cloneStringMap(panel.AlignmentParams),
		TreeMethod:             phylo.TreeMethod(strings.TrimSpace(panel.TreeMethod)),
		TreeParams:             cloneStringMap(panel.TreeParams),
	})
}

func cloneStringMap(values map[string]string) map[string]string {
	if len(values) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(values))
	for key, value := range values {
		out[key] = value
	}
	return out
}

func canvasItemSelectionSummary(total int, selected []bool) string {
	if total < 0 {
		total = 0
	}
	selectedCount := 0
	for _, ok := range selected {
		if ok {
			selectedCount++
		}
	}
	if selectedCount > total {
		selectedCount = total
	}
	return fmt.Sprintf("%d/%d lines", selectedCount, total)
}

func canvasItemRowNumbers(item model.CanvasItem) []int {
	out := make([]int, len(item.Rows))
	for i, row := range item.Rows {
		if row.RowNumber != 0 {
			out[i] = row.RowNumber
			continue
		}
		out[i] = i + 1
	}
	return out
}

func canvasKeywordRowAsBlastRow(row model.KeywordResultRow, fallback string) model.BlastResultRow {
	label := strings.TrimSpace(row.LabelName)
	if label == "" {
		label = strings.TrimSpace(fallback)
	}
	return model.BlastResultRow{
		LabelName:      label,
		PhgoAliases:    strings.TrimSpace(row.PhgoAliases),
		Protein:        strings.TrimSpace(firstNonEmptyText(row.ProteinID, row.TranscriptID, row.GeneIdentifier)),
		SubjectID:      firstNonEmptyText(row.ProteinID, row.TranscriptID, row.GeneIdentifier),
		Species:        strings.TrimSpace(row.Genome),
		SourceDatabase: strings.TrimSpace(row.SourceDatabase),
		TranscriptID:   strings.TrimSpace(row.TranscriptID),
		SequenceID:     strings.TrimSpace(row.SequenceID),
		Defline:        strings.TrimSpace(row.Description),
	}
}

func canvasFastaRowAsBlastRow(source model.QuerySequenceSource, fallback string) model.BlastResultRow {
	label := strings.TrimSpace(source.LabelName)
	if label == "" {
		label = strings.TrimSpace(fallback)
	}
	return model.BlastResultRow{
		LabelName:      label,
		PhgoAliases:    strings.TrimSpace(source.PhgoAliases),
		Protein:        firstNonEmptyText(source.ProteinID, source.TranscriptID, source.GeneID),
		SubjectID:      firstNonEmptyText(source.ProteinID, source.TranscriptID, source.GeneID),
		Species:        strings.TrimSpace(source.OrganismShort),
		SourceDatabase: strings.TrimSpace(source.SourceDatabase),
		TranscriptID:   strings.TrimSpace(source.TranscriptID),
		SequenceID:     strings.TrimSpace(source.PreferredSequenceID),
		Defline:        strings.TrimSpace(source.Annotation),
	}
}

func cloneCanvasItems(items []model.CanvasItem) []model.CanvasItem {
	out := make([]model.CanvasItem, len(items))
	for i := range items {
		out[i] = model.CanvasItem{
			Title:         items[i].Title,
			Subtitle:      items[i].Subtitle,
			Kind:          items[i].Kind,
			Selected:      append([]bool(nil), items[i].Selected...),
			MSAFlags:      append([]bool(nil), items[i].MSAFlags...),
			SourceLabel:   items[i].SourceLabel,
			ImportedFrom:  items[i].ImportedFrom,
			ActiveColumns: append([]model.CanvasColumn(nil), items[i].ActiveColumns...),
			Rows:          make([]model.CanvasRow, len(items[i].Rows)),
		}
		for j := range items[i].Rows {
			row := items[i].Rows[j]
			out[i].Rows[j].RowNumber = row.RowNumber
			out[i].Rows[j].Kind = row.Kind
			out[i].Rows[j].DisplayName = row.DisplayName
			out[i].Rows[j].DisplayNameLocked = row.DisplayNameLocked
			if row.SequenceData != nil {
				copySequence := *row.SequenceData
				out[i].Rows[j].SequenceData = &copySequence
			}
			if row.SequenceReady != nil {
				ready := *row.SequenceReady
				out[i].Rows[j].SequenceReady = &ready
			}
			if row.KeywordRow != nil {
				copyRow := *row.KeywordRow
				if row.KeywordRow.ExtraColumns != nil {
					copyRow.ExtraColumns = make(map[string]string, len(row.KeywordRow.ExtraColumns))
					for key, value := range row.KeywordRow.ExtraColumns {
						copyRow.ExtraColumns[key] = value
					}
				}
				out[i].Rows[j].KeywordRow = &copyRow
			}
			if row.BlastRow != nil {
				copyRow := *row.BlastRow
				out[i].Rows[j].BlastRow = &copyRow
			}
			if row.FASTA != nil {
				copySource := *row.FASTA
				out[i].Rows[j].FASTA = &copySource
			}
		}
	}
	return out
}

func tableStateKey(prefix string, columns []tui.TableColumn, rows []tui.TableRow) string {
	parts := make([]string, 0, 1+len(columns)+len(rows))
	parts = append(parts, prefix)
	for _, column := range columns {
		parts = append(parts, column.ID+"\x00"+column.Header)
	}
	for _, row := range rows {
		parts = append(parts, row.Group+"\x00"+strings.Join(row.Cells, "\x00"))
	}
	return prefix + ":" + digestStrings(parts)
}

func digestStrings(parts []string) string {
	hash := sha1.New()
	for _, part := range parts {
		_, _ = hash.Write([]byte(part))
		_, _ = hash.Write([]byte{0xff})
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func cloneBoolMatrixPrompt(values [][]bool) [][]bool {
	out := make([][]bool, len(values))
	for i := range values {
		out[i] = append([]bool(nil), values[i]...)
	}
	return out
}

func setAllPrompt(values []bool, value bool) {
	for i := range values {
		values[i] = value
	}
}

func selectedByRunFromItems(items []tui.BlastRunItem) [][]bool {
	out := make([][]bool, len(items))
	for i := range items {
		out[i] = append([]bool(nil), items[i].Selected...)
	}
	return out
}

func filterFlagsByRunFromItems(items []tui.BlastRunItem) [][]bool {
	out := make([][]bool, len(items))
	for i := range items {
		out[i] = append([]bool(nil), items[i].FilterFlags...)
	}
	return out
}

func blastDisplayColumns(rows []model.BlastResultRow) []tableColumnValue[model.BlastResultRow] {
	options := ColumnDisplayOptions{DatabaseDisplay: databaseDisplayNameForRows(rows), Multiline: true}
	defByID := map[string]tableColumnValue[model.BlastResultRow]{
		"label_name": {
			ID:       "label_name",
			Header:   ColumnCompactHeader("label_name", options),
			Sortable: true,
			Value: func(row model.BlastResultRow) string {
				return blastLabelName(row)
			},
		},
		"labelname_type": {
			ID:       "labelname_type",
			Header:   ColumnCompactHeader("labelname_type", options),
			Sortable: true,
			Value: func(row model.BlastResultRow) string {
				return strings.TrimSpace(row.LabelNameType)
			},
		},
		"phgo_alias": {
			ID:       "phgo_alias",
			Header:   ColumnCompactHeader("phgo_alias", options),
			Sortable: true,
			Value: func(row model.BlastResultRow) string {
				return strings.TrimSpace(row.PhgoAliases)
			},
		},
		"protein": {
			ID:       "protein",
			Header:   ColumnCompactHeader("protein", options),
			Sortable: true,
			Value: func(row model.BlastResultRow) string {
				return firstNonEmptyText(row.Protein, row.SubjectID)
			},
		},
		"blast_labelname": {
			ID:       "blast_labelname",
			Header:   ColumnCompactHeader("blast_labelname", options),
			Sortable: true,
			Value: func(row model.BlastResultRow) string {
				return strings.TrimSpace(row.BlastLabelName)
			},
		},
		"blast_geneid": {
			ID:       "blast_geneid",
			Header:   ColumnCompactHeader("blast_geneid", options),
			Sortable: true,
			Value: func(row model.BlastResultRow) string {
				return strings.TrimSpace(row.BlastGeneID)
			},
		},
		"percent_identity": {
			ID:       "percent_identity",
			Header:   ColumnCompactHeader("percent_identity", options),
			Sortable: true,
			Value: func(row model.BlastResultRow) string {
				return fmt.Sprintf("%.2f", row.PercentIdentity)
			},
		},
		"e_value": {
			ID:       "e_value",
			Header:   ColumnCompactHeader("e_value", options),
			Sortable: true,
			Value: func(row model.BlastResultRow) string {
				return strings.TrimSpace(row.EValue)
			},
		},
		"uniprot_accession": {
			ID:        "uniprot_accession",
			Header:    ColumnCompactHeader("uniprot_accession", options),
			Sortable:  true,
			Reference: "uniprot",
			Value: func(row model.BlastResultRow) string {
				if !blastRowHasUniProtData(row) {
					return ""
				}
				return strings.TrimSpace(row.UniProtAccession)
			},
		},
		"uniprot_reviewed": {
			ID:        "uniprot_reviewed",
			Header:    ColumnCompactHeader("uniprot_reviewed", options),
			Sortable:  true,
			Reference: "uniprot",
			Value: func(row model.BlastResultRow) string {
				if !blastRowHasUniProtData(row) {
					return ""
				}
				return strings.TrimSpace(row.UniProtReviewed)
			},
		},
		"uniprot_protein_name": {
			ID:        "uniprot_protein_name",
			Header:    ColumnCompactHeader("uniprot_protein_name", options),
			Sortable:  true,
			Reference: "uniprot",
			Value: func(row model.BlastResultRow) string {
				if !blastRowHasUniProtData(row) {
					return ""
				}
				return strings.TrimSpace(row.UniProtProteinName)
			},
		},
		"uniprot_gene_names": {
			ID:        "uniprot_gene_names",
			Header:    ColumnCompactHeader("uniprot_gene_names", options),
			Sortable:  true,
			Reference: "uniprot",
			Value: func(row model.BlastResultRow) string {
				if !blastRowHasUniProtData(row) {
					return ""
				}
				return strings.TrimSpace(row.UniProtGeneNames)
			},
		},
		"uniprot_keywords": {
			ID:        "uniprot_keywords",
			Header:    ColumnCompactHeader("uniprot_keywords", options),
			Sortable:  true,
			Reference: "uniprot",
			Value: func(row model.BlastResultRow) string {
				if !blastRowHasUniProtData(row) {
					return ""
				}
				return strings.TrimSpace(row.UniProtKeywords)
			},
		},
		"uniprot_ec": {
			ID:        "uniprot_ec",
			Header:    ColumnCompactHeader("uniprot_ec", options),
			Sortable:  true,
			Reference: "uniprot",
			Value: func(row model.BlastResultRow) string {
				if !blastRowHasUniProtData(row) {
					return ""
				}
				return strings.TrimSpace(row.UniProtEC)
			},
		},
		"uniprot_go": {
			ID:        "uniprot_go",
			Header:    ColumnCompactHeader("uniprot_go", options),
			Sortable:  true,
			Reference: "uniprot",
			Value: func(row model.BlastResultRow) string {
				if !blastRowHasUniProtData(row) {
					return ""
				}
				return strings.TrimSpace(row.UniProtGO)
			},
		},
		"target_uniprot_canonical_length_percent": {
			ID:        "target_uniprot_canonical_length_percent",
			Header:    ColumnCompactHeader("target_uniprot_canonical_length_percent", options),
			Sortable:  true,
			Reference: "uniprot",
			Value: func(row model.BlastResultRow) string {
				if !blastRowHasUniProtData(row) {
					return ""
				}
				return strings.TrimSpace(row.TargetUniProtCanonicalLengthPercent)
			},
		},
		"align_query_length_percent": {
			ID:       "align_query_length_percent",
			Header:   ColumnCompactHeader("align_query_length_percent", options),
			Sortable: true,
			Value: func(row model.BlastResultRow) string {
				return blastAlignQueryLengthPercent(row)
			},
		},
		"phgo_motif_matches": {
			ID: "phgo_motif_matches", Header: ColumnCompactHeader("phgo_motif_matches", options), Sortable: true,
			Value: func(row model.BlastResultRow) string { return strings.TrimSpace(row.PhgoMotifMatches) },
		},
		"target_length": {
			ID:       "target_length",
			Header:   ColumnCompactHeader("target_length", options),
			Sortable: true,
			Value: func(row model.BlastResultRow) string {
				return fmt.Sprintf("%d", row.TargetLength)
			},
		},
		"align_len": {
			ID:       "align_len",
			Header:   ColumnCompactHeader("align_len", options),
			Sortable: true,
			Value: func(row model.BlastResultRow) string {
				return fmt.Sprintf("%d", row.AlignLength)
			},
		},
		"query_length": {
			ID:       "query_length",
			Header:   ColumnCompactHeader("query_length", options),
			Sortable: true,
			Value: func(row model.BlastResultRow) string {
				return fmt.Sprintf("%d", row.QueryLength)
			},
		},
		"uniprot_canonical_length": {
			ID:        "uniprot_canonical_length",
			Header:    ColumnCompactHeader("uniprot_canonical_length", options),
			Sortable:  true,
			Reference: "uniprot",
			Value: func(row model.BlastResultRow) string {
				if !blastRowHasUniProtData(row) {
					return ""
				}
				return strings.TrimSpace(row.UniProtCanonicalLength)
			},
		},
		"interpro_entry_name": {
			ID:        "interpro_entry_name",
			Header:    ColumnCompactHeader("interpro_entry_name", options),
			Sortable:  true,
			Reference: "interpro",
			Value: func(row model.BlastResultRow) string {
				if !blastRowHasInterProData(row) {
					return ""
				}
				return strings.TrimSpace(row.InterProEntryName)
			},
		},
		"interpro_entry_type": {
			ID:        "interpro_entry_type",
			Header:    ColumnCompactHeader("interpro_entry_type", options),
			Sortable:  true,
			Reference: "interpro",
			Value: func(row model.BlastResultRow) string {
				if !blastRowHasInterProData(row) {
					return ""
				}
				return strings.TrimSpace(row.InterProEntryType)
			},
		},
		"interpro_coverage_percent": {
			ID:        "interpro_coverage_percent",
			Header:    ColumnCompactHeader("interpro_coverage_percent", options),
			Sortable:  true,
			Reference: "interpro",
			Value: func(row model.BlastResultRow) string {
				if !blastRowHasInterProData(row) {
					return ""
				}
				return strings.TrimSpace(row.InterProCoveragePercent)
			},
		},
		"interpro_match_regions": {
			ID:        "interpro_match_regions",
			Header:    ColumnCompactHeader("interpro_match_regions", options),
			Sortable:  true,
			Reference: "interpro",
			Value: func(row model.BlastResultRow) string {
				if !blastRowHasInterProData(row) {
					return ""
				}
				return strings.TrimSpace(row.InterProMatchRegions)
			},
		},
		"interpro_accessions": {ID: "interpro_accessions", Header: ColumnCompactHeader("interpro_accessions", options), Sortable: true, Reference: "interpro", Value: func(row model.BlastResultRow) string {
			if !blastRowHasInterProData(row) {
				return ""
			}
			return strings.TrimSpace(row.InterProAccessions)
		}},
		"interpro_signature_accessions": {ID: "interpro_signature_accessions", Header: ColumnCompactHeader("interpro_signature_accessions", options), Sortable: true, Reference: "interpro", Value: func(row model.BlastResultRow) string {
			if !blastRowHasInterProData(row) {
				return ""
			}
			return strings.TrimSpace(row.InterProSignatureAccessions)
		}},
		"interpro_pfam_accessions": {ID: "interpro_pfam_accessions", Header: ColumnCompactHeader("interpro_pfam_accessions", options), Sortable: true, Reference: "interpro", Value: func(row model.BlastResultRow) string {
			if !blastRowHasInterProData(row) {
				return ""
			}
			return strings.TrimSpace(row.InterProPfamAccessions)
		}},
		"species": {
			ID:       "species",
			Header:   ColumnCompactHeader("species", options),
			Sortable: true,
			Value: func(row model.BlastResultRow) string {
				return row.Species
			},
		},
	}
	ids := blastDisplayColumnIDsForRows(rows)
	defs := make([]tableColumnValue[model.BlastResultRow], 0, len(ids))
	for _, id := range ids {
		if id == "label_name" && !blastRowsHaveLabelName(rows) {
			continue
		}
		if def, ok := defByID[id]; ok {
			if def.Help == "" {
				def.Help = ColumnHelpText(id)
			}
			defs = append(defs, def)
		}
	}
	return defs
}

func blastDisplayColumnIDsForRows(rows []model.BlastResultRow) []string {
	withUniProt := blastRowsHaveUniProtReference(rows)
	withInterPro := blastRowsHaveInterProReference(rows)
	ids := BlastDisplayColumnIDs(sourceDatabaseForBlastRows(rows), blastRowsProgram(rows), withUniProt, withInterPro)
	if !blastRowsHaveMotifChecker(rows) {
		ids = filteredColumnIDs(ids, "phgo_motif_matches")
	}
	return ids
}

func blastRowsHaveMotifChecker(rows []model.BlastResultRow) bool {
	for _, row := range rows {
		if row.MotifCheckerEnabled {
			return true
		}
	}
	return false
}

func databaseDisplayNameForRows(rows []model.BlastResultRow) string {
	for _, row := range rows {
		switch strings.ToLower(strings.TrimSpace(row.SourceDatabase)) {
		case "lemna":
			return "lemna"
		case "phytozome":
			return "Phytozome"
		case "":
			continue
		default:
			return strings.TrimSpace(row.SourceDatabase)
		}
	}
	return "target"
}

func blastDetailColumnIDsForRow(row model.BlastResultRow) []string {
	ids := BlastDetailColumnIDs(strings.TrimSpace(row.SourceDatabase), strings.TrimSpace(row.BlastProgram), row.UniProtReferenceEnabled, row.InterProReferenceEnabled)
	if !row.MotifCheckerEnabled {
		ids = filteredColumnIDs(ids, "phgo_motif_matches")
	}
	return ids
}

func blastRowsHaveUniProtReference(rows []model.BlastResultRow) bool {
	for _, row := range rows {
		if row.UniProtReferenceEnabled {
			return true
		}
	}
	return false
}

func blastRowHasUniProtData(row model.BlastResultRow) bool {
	return strings.TrimSpace(row.UniProtAccession) != ""
}

func blastColumnIsUniProtReference(id string) bool {
	return blastColumnIsUniProtLike(id)
}

func blastRowsHaveInterProReference(rows []model.BlastResultRow) bool {
	for _, row := range rows {
		if row.InterProReferenceEnabled {
			return true
		}
	}
	return false
}

func blastRowHasInterProData(row model.BlastResultRow) bool {
	return strings.TrimSpace(row.InterProAccessions) != "" ||
		strings.TrimSpace(row.InterProEntryName) != "" ||
		strings.TrimSpace(row.InterProEntryType) != "" ||
		strings.TrimSpace(row.InterProCoveragePercent) != "" ||
		strings.TrimSpace(row.InterProMatchRegions) != "" ||
		strings.TrimSpace(row.InterProSignatureAccessions) != "" ||
		strings.TrimSpace(row.InterProPfamAccessions) != ""
}

func blastColumnIsInterProReference(id string) bool {
	return blastColumnIsInterProLike(id)
}

func blastRowsFromLemna(rows []model.BlastResultRow) bool {
	return strings.EqualFold(sourceDatabaseForBlastRows(rows), "lemna")
}

func blastRowsProgram(rows []model.BlastResultRow) string {
	for _, row := range rows {
		if program := strings.ToUpper(strings.TrimSpace(row.BlastProgram)); program != "" {
			return program
		}
	}
	return ""
}

func blastRowsHaveLabelName(rows []model.BlastResultRow) bool {
	for _, row := range rows {
		if blastLabelName(row) != "" {
			return true
		}
	}
	return false
}

func keywordDisplayColumns(rows []model.KeywordResultRow) []tableColumnValue[model.KeywordResultRow] {
	options := ColumnDisplayOptions{DatabaseDisplay: "keyword", Multiline: true}
	defByID := map[string]tableColumnValue[model.KeywordResultRow]{
		"source_database": {
			ID:       "source_database",
			Header:   ColumnCompactHeader("source_database", options),
			Sortable: true,
			Value: func(row model.KeywordResultRow) string {
				return strings.TrimSpace(row.SourceDatabase)
			},
		},
		"search_term": {
			ID:       "search_term",
			Header:   ColumnCompactHeader("search_term", options),
			Sortable: false,
			Value: func(row model.KeywordResultRow) string {
				return row.SearchTerm
			},
		},
		"search_type": {
			ID:       "search_type",
			Header:   ColumnCompactHeader("search_type", options),
			Sortable: true,
			Value: func(row model.KeywordResultRow) string {
				return row.SearchType
			},
		},
		"label_name": {
			ID:       "label_name",
			Header:   ColumnCompactHeader("label_name", options),
			Sortable: true,
			Value: func(row model.KeywordResultRow) string {
				return keywordLabelName(row)
			},
		},
		"labelname_type": {
			ID:       "labelname_type",
			Header:   ColumnCompactHeader("labelname_type", options),
			Sortable: true,
			Value: func(row model.KeywordResultRow) string {
				return strings.TrimSpace(row.LabelNameType)
			},
		},
		"phgo_alias": {
			ID:       "phgo_alias",
			Header:   ColumnCompactHeader("phgo_alias", options),
			Sortable: true,
			Value: func(row model.KeywordResultRow) string {
				return keywordPhgoAliases(row)
			},
		},
		"gene_locus": {
			ID:       "gene_locus",
			Header:   ColumnCompactHeader("gene_locus", options),
			Sortable: true,
			Value: func(row model.KeywordResultRow) string {
				return strings.TrimSpace(row.GeneLocus)
			},
		},
		"gene_identifier": {
			ID:       "gene_identifier",
			Header:   ColumnCompactHeader("gene_identifier", options),
			Sortable: true,
			Value: func(row model.KeywordResultRow) string {
				return strings.TrimSpace(row.GeneIdentifier)
			},
		},
		"protein_id": {
			ID:       "protein_id",
			Header:   ColumnCompactHeader("protein_id", options),
			Sortable: true,
			Value: func(row model.KeywordResultRow) string {
				return strings.TrimSpace(row.ProteinID)
			},
		},
		"transcript": {
			ID:       "transcript",
			Header:   ColumnCompactHeader("transcript", options),
			Sortable: true,
			Value: func(row model.KeywordResultRow) string {
				return row.TranscriptID
			},
		},
		"description": {
			ID:       "description",
			Header:   ColumnCompactHeader("description", options),
			Sortable: true,
			Value: func(row model.KeywordResultRow) string {
				return row.Description
			},
		},
		"genome": {
			ID:       "genome",
			Header:   ColumnCompactHeader("genome", options),
			Sortable: true,
			Value: func(row model.KeywordResultRow) string {
				return row.Genome
			},
		},
		"uniprot": {
			ID:       "uniprot",
			Header:   ColumnCompactHeader("uniprot", options),
			Sortable: true,
			Value: func(row model.KeywordResultRow) string {
				return strings.TrimSpace(row.UniProt)
			},
		},
		"sequence_id": {
			ID: "sequence_id", Header: ColumnCompactHeader("sequence_id", options), Sortable: true,
			Value: func(row model.KeywordResultRow) string { return strings.TrimSpace(row.SequenceID) },
		},
	}
	for _, id := range []string{"cyp_match_method", "cyp_matched_search_term"} {
		columnID := id
		defByID[columnID] = tableColumnValue[model.KeywordResultRow]{
			ID:       columnID,
			Header:   ColumnCompactHeader(columnID, options),
			Sortable: true,
			Value: func(row model.KeywordResultRow) string {
				if row.ExtraColumns == nil {
					return ""
				}
				return strings.TrimSpace(row.ExtraColumns[columnID])
			},
		}
	}
	for _, id := range []string{
		"ncbi_assembly_accession", "ncbi_assembly_name", "ncbi_assembly_level", "ncbi_assembly_status", "ncbi_ftp_path",
		"ncbi_bioproject_accession", "ncbi_biosample_accession", "ncbi_sample_name", "ncbi_isolation_source", "ncbi_host",
		"ncbi_geo_loc_name", "ncbi_collection_date", "ncbi_library_strategy", "ncbi_library_source", "ncbi_platform",
		"ncbi_study_accession", "ncbi_experiment_accession", "ncbi_run_accession", "ncbi_layout", "ncbi_instrument_model",
		"ncbi_spots", "ncbi_bases", "ncbi_taxonomy_id", "ncbi_common_name", "ncbi_rank", "ncbi_lineage_summary",
		"ncbi_division", "ncbi_parent_taxonomy_id", "ncbi_rsid", "ncbi_dbvar_accession", "ncbi_phenotype",
		"ncbi_clinical_assertion", "ncbi_medgen_id", "ncbi_condition_summary", "ncbi_related_gene_summary", "ncbi_omim_id",
		"ncbi_clinvar_accession", "ncbi_clinical_significance", "ncbi_review_status",
		"ncbi_condition", "ncbi_variant_type", "ncbi_gtr_accession", "ncbi_test_name", "ncbi_test_type", "ncbi_method", "ncbi_lab",
		"ncbi_replaced_by", "ncbi_replacement_decision", "ncbi_requested_accession", "ncbi_replacement_accession",
	} {
		columnID := id
		defByID[columnID] = tableColumnValue[model.KeywordResultRow]{
			ID:       columnID,
			Header:   ColumnCompactHeader(columnID, options),
			Sortable: true,
			Value: func(row model.KeywordResultRow) string {
				if row.ExtraColumns == nil {
					return ""
				}
				return strings.TrimSpace(row.ExtraColumns[columnID])
			},
		}
	}
	ids := keywordDisplayColumnIDsForRows(rows)
	defs := make([]tableColumnValue[model.KeywordResultRow], 0, len(ids))
	for _, id := range ids {
		if id == "label_name" && !keywordRowsHaveLabelName(rows) {
			continue
		}
		if id == "gene_locus" && !keywordRowsHaveGeneLocus(rows) {
			continue
		}
		if id == "gene_identifier" && !keywordRowsHaveGeneIdentifier(rows) {
			continue
		}
		if id == "protein_id" && !keywordRowsHaveProteinID(rows) {
			continue
		}
		if def, ok := defByID[id]; ok {
			if def.Help == "" {
				def.Help = ColumnHelpText(id)
			}
			defs = append(defs, def)
		}
	}
	return defs
}

func phytozomeKeywordDisplayColumns(rows []model.KeywordResultRow) []tableColumnValue[model.KeywordResultRow] {
	return keywordDisplayColumns(rows)
}

func keywordDisplayColumnIDsForRows(rows []model.KeywordResultRow) []string {
	if keywordRowsContainPLAZA(rows) {
		return KeywordDisplayColumnIDs("plaza")
	}
	return KeywordDisplayColumnIDs(sourceDatabaseForKeywordRows(rows))
}

func keywordDetailColumnIDsForRow(row model.KeywordResultRow) []string {
	if strings.EqualFold(strings.TrimSpace(row.SourceDatabase), "ncbi") {
		searchTypeID := ""
		resultDomain := ""
		if row.ExtraColumns != nil {
			searchTypeID = strings.TrimSpace(row.ExtraColumns["ncbi_search_type_id"])
			resultDomain = strings.TrimSpace(row.ExtraColumns["ncbi_result_domain"])
		}
		return KeywordDetailColumnIDs(NCBIKeywordDatabaseKeyForSearchType(searchTypeID, resultDomain))
	}
	return KeywordDetailColumnIDs(strings.TrimSpace(row.SourceDatabase))
}

func keywordRowsFromLemna(rows []model.KeywordResultRow) bool {
	return strings.EqualFold(sourceDatabaseForKeywordRows(rows), "lemna")
}

func keywordRowsHaveLabelName(rows []model.KeywordResultRow) bool {
	for _, row := range rows {
		if keywordLabelName(row) != "" {
			return true
		}
	}
	return false
}

func keywordRowsHaveProteinID(rows []model.KeywordResultRow) bool {
	for _, row := range rows {
		if strings.TrimSpace(row.ProteinID) != "" {
			return true
		}
	}
	return false
}

func keywordRowsHaveGeneIdentifier(rows []model.KeywordResultRow) bool {
	for _, row := range rows {
		if strings.TrimSpace(row.GeneIdentifier) != "" {
			return true
		}
	}
	return false
}

func keywordRowsHaveGeneLocus(rows []model.KeywordResultRow) bool {
	for _, row := range rows {
		if strings.TrimSpace(row.GeneLocus) != "" {
			return true
		}
	}
	return false
}

func sourceDatabaseForBlastRows(rows []model.BlastResultRow) string {
	for _, row := range rows {
		if value := strings.TrimSpace(row.SourceDatabase); value != "" {
			return value
		}
	}
	return "phytozome"
}

func sourceDatabaseForKeywordRows(rows []model.KeywordResultRow) string {
	if keywordRowsContainPLAZA(rows) {
		return "plaza"
	}
	if strings.EqualFold(keywordRowsSourceDatabaseName(rows), "ncbi") {
		searchTypeID := ""
		resultDomain := ncbi.ResultDomainFromKeywordRows(rows)
		for _, row := range rows {
			if row.ExtraColumns == nil {
				continue
			}
			if value := strings.TrimSpace(row.ExtraColumns["ncbi_search_type_id"]); value != "" {
				searchTypeID = value
				break
			}
		}
		return NCBIKeywordDatabaseKeyForSearchType(searchTypeID, resultDomain)
	}
	return keywordRowsSourceDatabaseName(rows)
}

func keywordRowsContainPLAZA(rows []model.KeywordResultRow) bool {
	for _, row := range rows {
		if strings.EqualFold(strings.TrimSpace(row.SourceDatabase), "plaza") {
			return true
		}
	}
	return false
}

func keywordRowsSourceDatabaseName(rows []model.KeywordResultRow) string {
	for _, row := range rows {
		if value := strings.TrimSpace(row.SourceDatabase); value != "" {
			return value
		}
	}
	return "phytozome"
}

func (p *Prompter) ExportBaseName(label string, backTarget error) (string, error) {
	promptLabel := strings.TrimSpace(label)
	if promptLabel == "" {
		promptLabel = "Export file name"
	}
	result, err := tui.RunTextInputPage(tui.TextInputPage{
		Path:        p.tuiPath("Startup", "Export", "File name"),
		Title:       promptLabel,
		Description: p.t("Enter one base name without extension. The program will create both '<name>.xlsx' and '<name>.fasta'."),
		Label:       p.t("File name"),
		AllowEmpty:  false,
		AllowBack:   true,
		AllowHome:   p.allowHome(true),
		ConfirmText: tui.ButtonSave,
	})
	if err != nil {
		return "", err
	}
	if navErr := tuiNavError(result.Nav, backTarget); navErr != nil {
		return "", navErr
	}
	name := sanitizeFileName(result.Text)
	if name == "" {
		return "", fmt.Errorf("file name cannot be empty")
	}
	return name, nil

}

type ExportSettingsOptions struct {
	ShowFamilyQueryPrepend bool
	PrependOnlyFirstQuery  bool
}

func (p *Prompter) ExportSettings(label string, allowFolder bool, allowEmptyFileName bool, mentionBlastHeaderFallback bool, backTarget error) (ExportSettings, error) {
	return p.ExportSettingsWithOptions(label, allowFolder, allowEmptyFileName, mentionBlastHeaderFallback, backTarget, ExportSettingsOptions{})
}

func (p *Prompter) ExportSettingsWithOptions(label string, allowFolder bool, allowEmptyFileName bool, mentionBlastHeaderFallback bool, backTarget error, options ExportSettingsOptions) (ExportSettings, error) {
	promptLabel := strings.TrimSpace(label)
	if promptLabel == "" {
		promptLabel = "Export file name"
	}
	message := "Enter export settings before generating files."
	if mentionBlastHeaderFallback {
		message = "Enter export settings before generating files. If this BLAST query has no label name, this file name will also be used inside the FASTA title header; using a gene label name is recommended."
	}
	defaults := p.lastExportSettings
	if strings.TrimSpace(defaults.FastaHeaderMode.String()) == "" {
		defaults.FastaHeaderMode = model.FastaHeaderModePhgo
		defaults.UsePhgoHeader = true
	}
	if !defaults.WriteText && !defaults.WriteExcel && !defaults.WriteRawExcel && !defaults.WriteReport && !defaults.WriteSession {
		defaults.WriteText = true
		defaults.WriteExcel = true
	}
	result, err := tui.RunExportSettingsModal(tui.ExportSettingsPage{
		Path:                   p.tuiPath("Startup", "Export", "Settings"),
		Title:                  p.t("Export settings"),
		Message:                p.t(message),
		FileLabel:              p.t(promptLabel),
		FolderLabel:            p.t("Output folder"),
		AllowFolder:            allowFolder,
		AllowEmptyFile:         allowEmptyFileName,
		ReportLabel:            p.t("Data analysis report (PDF)"),
		ReportInitial:          false,
		ShowReport:             false,
		ShowSession:            true,
		AllowBack:              true,
		AllowHome:              p.allowHome(true),
		ConfirmText:            tui.ButtonExport,
		SessionInitial:         defaults.WriteSession,
		SessionLabel:           p.t("Save session snapshot (.pgo)"),
		WriteText:              defaults.WriteText,
		WriteExcel:             defaults.WriteExcel,
		WriteRawExcel:          defaults.WriteRawExcel,
		ShowWriteText:          true,
		ShowWriteExcel:         true,
		ShowWriteRawExcel:      true,
		ShowFastaHeaderMode:    true,
		FastaHeaderMode:        string(model.NormalizeFastaHeaderMode(defaults.FastaHeaderMode, defaults.UsePhgoHeader)),
		UsePhgoHeader:          model.NormalizeFastaHeaderMode(defaults.FastaHeaderMode, defaults.UsePhgoHeader) == model.FastaHeaderModePhgo,
		FileInitial:            defaults.BaseName,
		FolderInitial:          defaults.FolderName,
		ShowFamilyQueryPrepend: options.ShowFamilyQueryPrepend,
		PrependOnlyFirstQuery:  defaults.PrependOnlyFirstQuery || options.PrependOnlyFirstQuery,
	})
	if err != nil {
		return ExportSettings{}, err
	}
	if navErr := tuiNavError(result.Nav, backTarget); navErr != nil {
		return ExportSettings{}, navErr
	}
	name := sanitizeFileName(result.FileName)
	if name == "" && !allowEmptyFileName {
		return ExportSettings{}, fmt.Errorf("file name cannot be empty")
	}
	settings := ExportSettings{
		BaseName:   name,
		FolderName: sanitizeFileName(result.FolderName),
		// PDF data-analysis reports are retained in source for compatibility but
		// are permanently disabled and never run.
		WriteReport:           false,
		WriteSession:          result.WriteSession,
		WriteText:             result.WriteText,
		WriteConvertedFasta:   false,
		WriteAllRows:          result.WriteAllRows,
		WriteExcel:            result.WriteExcel,
		WriteRawExcel:         result.WriteRawExcel,
		FastaHeaderMode:       model.NormalizeFastaHeaderMode(model.FastaHeaderMode(result.FastaHeaderMode), result.UsePhgoHeader),
		UsePhgoHeader:         result.UsePhgoHeader,
		PrependOnlyFirstQuery: result.PrependOnlyFirstQuery,
	}
	p.lastExportSettings = settings
	return settings, nil
}

// PostRunAction prompts the user for what to do after a completed run.
// It returns one of:
//   - "change_query"   : enter a new query for the same species
//   - "change_species" : go back to species search/selection within the current mode
//   - "home"           : return to database/mode selection
//   - "exit"           : quit the wizard
func (p *Prompter) PostRunAction(mode string, lemnaMode bool, backTarget error) (string, error) {
	modeLabel := strings.TrimSpace(mode)
	if modeLabel == "" {
		modeLabel = "workflow"
	}
	inputLabel := "Re-enter keyword"
	if strings.EqualFold(modeLabel, "blast") {
		inputLabel = "Re-enter BLAST"
	}
	speciesLabel := "Search species again"
	if lemnaMode {
		speciesLabel = "Select species again"
	}
	result, err := tui.RunChoiceModalPage(tui.ChoiceModalPage{
		Path:    p.tuiPath("Startup", "Run complete", "Next action"),
		Title:   p.t("What would you like to do next?"),
		Message: p.t("Choose how to continue after this completed run."),
		Choices: []tui.Choice{
			{
				Value:       "change_query",
				Label:       inputLabel,
				Description: fmt.Sprintf("Enter a new %s query for the same species", modeLabel),
			},
			{
				Value:       "change_species",
				Label:       speciesLabel,
				Description: fmt.Sprintf("Choose another species and run %s", modeLabel),
			},
			{
				Value:       "exit",
				Label:       "Exit",
				Description: "Exit",
			},
		},
		ConfirmText: tui.ButtonSelect,
		AllowClose:  true,
	})
	if err != nil {
		return "", err
	}
	if result.Nav == tui.NavBack {
		return "stay", nil
	}
	if result.Value == "close" {
		return "stay", nil
	}
	if result.Value == "" {
		return "exit", nil
	}
	return result.Value, nil

}

func toggleSelections(selected []bool, order []int, fields []string) error {
	for _, field := range fields {
		indexes, err := parseRowSpec(field, len(order))
		if err != nil {
			return err
		}
		for _, displayIndex := range indexes {
			rowIndex := order[displayIndex-1]
			selected[rowIndex] = !selected[rowIndex]
		}
	}
	return nil
}

func applySelectionCommand(selected []bool, order []int, args []string, value bool) error {
	if len(args) == 0 {
		return fmt.Errorf("missing selection arguments")
	}

	switch args[0] {
	case "up", "down":
		if len(args) != 2 {
			return fmt.Errorf("use '%s <row>' with exactly one row number", args[0])
		}
		index, err := strconv.Atoi(args[1])
		if err != nil {
			return fmt.Errorf("invalid row number %q", args[1])
		}
		if index < 1 || index > len(order) {
			return fmt.Errorf("row %d out of range", index)
		}

		var indexes []int
		if args[0] == "up" {
			indexes = make([]int, 0, index)
			for i := 1; i <= index; i++ {
				indexes = append(indexes, i)
			}
		} else {
			indexes = make([]int, 0, len(order)-index+1)
			for i := index; i <= len(order); i++ {
				indexes = append(indexes, i)
			}
		}
		setDisplayIndexes(selected, order, indexes, value)
		return nil
	default:
		indexes := make([]int, 0, len(args))
		for _, arg := range args {
			parsed, err := parseRowSpec(arg, len(order))
			if err != nil {
				return err
			}
			indexes = append(indexes, parsed...)
		}
		setDisplayIndexes(selected, order, indexes, value)
		return nil
	}
}

func setDisplayIndexes(selected []bool, order []int, indexes []int, value bool) {
	for _, displayIndex := range indexes {
		rowIndex := order[displayIndex-1]
		selected[rowIndex] = value
	}
}

func countSelected(selected []bool) int {
	total := 0
	for _, value := range selected {
		if value {
			total++
		}
	}
	return total
}

func parseRowSpec(spec string, max int) ([]int, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return nil, fmt.Errorf("empty row spec")
	}
	if strings.Contains(spec, "~") {
		parts := strings.Split(spec, "~")
		if len(parts) != 2 {
			return nil, fmt.Errorf("invalid range %q", spec)
		}
		start, err := strconv.Atoi(strings.TrimSpace(parts[0]))
		if err != nil {
			return nil, fmt.Errorf("invalid range start %q", parts[0])
		}
		end, err := strconv.Atoi(strings.TrimSpace(parts[1]))
		if err != nil {
			return nil, fmt.Errorf("invalid range end %q", parts[1])
		}
		if start < 1 || end < 1 || start > max || end > max {
			return nil, fmt.Errorf("range %q out of bounds", spec)
		}
		if start > end {
			start, end = end, start
		}
		indexes := make([]int, 0, end-start+1)
		for i := start; i <= end; i++ {
			indexes = append(indexes, i)
		}
		return indexes, nil
	}

	index, err := strconv.Atoi(spec)
	if err != nil {
		return nil, fmt.Errorf("invalid row number %q", spec)
	}
	if index < 1 || index > max {
		return nil, fmt.Errorf("row %d out of range", index)
	}
	return []int{index}, nil
}

func commandTargetValue(command string) (bool, bool) {
	switch command {
	case "on", "select":
		return true, true
	case "off", "unselect":
		return false, true
	default:
		return false, false
	}
}

func defaultRowOrder(size int) []int {
	order := make([]int, size)
	for i := range order {
		order[i] = i
	}
	return order
}

func identityRowOrder(rows []model.BlastResultRow) []int {
	order := defaultRowOrder(len(rows))
	sort.SliceStable(order, func(i, j int) bool {
		left := rows[order[i]]
		right := rows[order[j]]
		if left.PercentIdentity != right.PercentIdentity {
			return left.PercentIdentity > right.PercentIdentity
		}
		return order[i] < order[j]
	})
	return order
}

// FetchErrorAction prompts the user when a fetch (gene/sequence) operation fails.
func (p *Prompter) FetchErrorAction(description string, backTarget error) (string, error) {
	return p.recoveryErrorAction(
		p.tuiPath("Startup", "Recovery", "Fetch error"),
		p.t("Fetch error"),
		"Failed to fetch: "+description,
		true,
		backTarget,
	)
}

// WorkflowErrorAction prompts the user when a higher-level wizard step fails.
func (p *Prompter) WorkflowErrorAction(description string, backTarget error) (string, error) {
	return p.recoveryErrorAction(
		p.tuiPath("Startup", "Recovery", "Workflow error"),
		p.t("Workflow error"),
		"Step failed: "+description,
		false,
		backTarget,
	)
}

// BlastSubmitErrorAction prompts the user after a BLAST submission failure.
func (p *Prompter) BlastSubmitErrorAction(description string) (string, error) {
	return p.recoveryErrorAction(
		p.tuiPath("Startup", "Recovery", "BLAST submit error"),
		p.t("BLAST submit error"),
		"Step failed: "+description,
		false,
		ErrBackToQueryInput,
	)
}

func (p *Prompter) NCBIReplacementAction(oldAccession string, newAccession string) (string, error) {
	oldAccession = strings.TrimSpace(oldAccession)
	newAccession = strings.TrimSpace(newAccession)
	result, err := tui.RunChoiceModalPage(tui.ChoiceModalPage{
		Path:  p.tuiPath("Startup", "Species", "Keyword input", "NCBI protein update"),
		Title: "NCBI protein update",
		Message: fmt.Sprintf(
			"NCBI says protein %s has been updated and replaced by %s.\n\nChoose which accession to use for this search. The default is the old accession.",
			oldAccession,
			newAccession,
		),
		Choices: []tui.Choice{
			{Value: "old", Label: "Use old accession", Description: oldAccession},
			{Value: "new", Label: "Use new accession", Description: newAccession},
			{Value: "all_old", Label: "Always use old in this run", Description: "Apply old-accession choice to later NCBI updates in this run."},
			{Value: "all_new", Label: "Always use new in this run", Description: "Apply new-accession choice to later NCBI updates in this run."},
		},
		ConfirmText: tui.ButtonOK,
		AllowClose:  true,
	})
	if err != nil {
		return "", err
	}
	if result.Value == "" || result.Value == "close" {
		return "", ErrDialogClosed
	}
	return result.Value, nil
}

func (p *Prompter) recoveryErrorAction(path []string, title string, message string, allowSkip bool, backTarget error) (string, error) {
	result, err := tui.RunRecoveryModalPage(tui.RecoveryModalPage{
		Path:      path,
		Title:     title,
		Message:   message,
		AllowSkip: allowSkip,
		AllowBack: backTarget != nil,
	})
	if err != nil {
		return "", err
	}
	if navErr := tuiNavError(result.Nav, backTarget); navErr != nil {
		return "", navErr
	}
	if result.Value == "" {
		return "close", nil
	}
	return result.Value, nil
}

// BlastPlusInstallAction prompts the user when local BLAST needs BLAST+.
// It returns:
//   - "install" : download and install managed BLAST+ for this app
//   - "back"    : return to BLAST query input
func (p *Prompter) BlastPlusInstallAction(description string) (string, error) {
	result, err := tui.RunActionModalPage(tui.ActionModalPage{
		Path:    p.tuiPath("Startup", "Recovery", "Fetch error"),
		Title:   p.t("Fetch error"),
		Message: "Failed to fetch: " + description + "\n\nNCBI BLAST+ is required. Install a managed copy now and continue the current operation?",
		Actions: []tui.Action{
			{Value: "close", Label: tui.ButtonClose},
		},
		ConfirmText:  tui.ButtonInstall,
		ConfirmValue: "install",
	})
	if err != nil {
		return "", err
	}
	if navErr := tuiNavError(result.Nav, ErrBackToQueryInput); navErr != nil {
		return "", navErr
	}
	if result.Value == "close" || result.Value == "" {
		return "", ErrDialogClosed
	}
	if result.Value != "" {
		return result.Value, nil
	}
	return "", ErrDialogClosed

}

// TreeRuntimeInstallAction prompts the user when the phylogenetic tree tools need the app-local PHgo runtime folder.
// It returns:
//   - "install" : recheck the bundled app-local PHgo runtime files after the user fixes the package
func (p *Prompter) TreeRuntimeInstallAction(description string) (string, error) {
	result, err := tui.RunActionModalPage(tui.ActionModalPage{
		Path:    p.tuiPath("Startup", "Canvas", "Tree tools"),
		Title:   p.t("PHgo runtime required"),
		Message: "The PHgo tree runtime is required for phylogenetic tree alignment and tree inference.\n\n" + strings.TrimSpace(description) + "\n\nAfter you restore the bundled application-local PHgo runtime files, continue opening the tree tools?",
		Actions: []tui.Action{
			{Value: "close", Label: tui.ButtonClose},
		},
		ConfirmText:  "Retry",
		ConfirmValue: "install",
	})
	if err != nil {
		return "", err
	}
	if navErr := tuiNavError(result.Nav, ErrBackToQueryInput); navErr != nil {
		return "", navErr
	}
	if result.Value == "close" || result.Value == "" {
		return "", ErrDialogClosed
	}
	if result.Value != "" {
		return result.Value, nil
	}
	return "", ErrDialogClosed
}

// IQTreeInstallAction asks before downloading or updating the optional official
// IQ-TREE 3 release selected by the user.
func (p *Prompter) IQTreeInstallAction(installedVersion string, latestVersion string, update bool) (string, error) {
	title := "Download IQ-TREE 3?"
	message := fmt.Sprintf("IQ-TREE %s is required for the selected tree-inference program. Download the official release for this operating system now?", latestVersion)
	confirm := "Download"
	if update {
		title = "Update IQ-TREE 3?"
		message = fmt.Sprintf("IQ-TREE %s is installed and IQ-TREE %s is available. Update the PHgo-managed copy now?", installedVersion, latestVersion)
		confirm = "Update"
	}
	result, err := tui.RunActionModalPage(tui.ActionModalPage{
		Path:         p.tuiPath("Startup", "Canvas", "Tree tools", "IQ-TREE 3"),
		Title:        title,
		Message:      message,
		Actions:      []tui.Action{{Value: "later", Label: "Later"}},
		ConfirmText:  confirm,
		ConfirmValue: "install",
	})
	if err != nil {
		return "", err
	}
	if result.Value == "" {
		return "later", nil
	}
	return result.Value, nil
}

func parseKeywordIdentityValues(lines []string) []string {
	values := make([]string, 0, len(lines))
	for _, line := range lines {
		for _, token := range strings.Fields(line) {
			if token == "~" {
				values = append(values, "")
				continue
			}
			values = append(values, token)
		}
	}
	return values
}

func countKeywordResultRows(groups []model.KeywordSearchGroup) int {
	total := 0
	for _, group := range groups {
		total += len(group.Rows)
	}
	return total
}

func parseBlastIdentityValues(lines []string) []string {
	values := make([]string, 0, len(lines))
	for _, line := range lines {
		if line == "~" {
			values = append(values, "")
			continue
		}
		values = append(values, strings.TrimSpace(line))
	}
	return values
}

func keywordLabelName(row model.KeywordResultRow) string {
	return strings.TrimSpace(row.LabelName)
}

func keywordPhgoAliases(row model.KeywordResultRow) string {
	return strings.TrimSpace(row.PhgoAliases)
}

func blastLabelName(row model.BlastResultRow) string {
	return strings.TrimSpace(row.LabelName)
}

func keywordRowDetail(row model.KeywordResultRow) string {
	values := map[string]string{
		"source_database":       row.SourceDatabase,
		"search_term":           row.SearchTerm,
		"search_type":           row.SearchType,
		"label_name":            keywordLabelName(row),
		"labelname_type":        strings.TrimSpace(row.LabelNameType),
		"phgo_alias":            keywordPhgoAliases(row),
		"gene_locus":            row.GeneLocus,
		"protein_id":            row.ProteinID,
		"transcript":            row.TranscriptID,
		"gene_identifier":       row.GeneIdentifier,
		"genome":                row.Genome,
		"location":              row.Location,
		"alias":                 row.Aliases,
		"symbols":               row.Symbols,
		"synonyms":              row.Synonyms,
		"uniprot":               row.UniProt,
		"description":           row.Description,
		"comments":              row.Comments,
		"auto_define":           row.AutoDefine,
		"gene_report_url":       row.GeneReportURL,
		"sequence_header_label": row.SequenceHeaderLabel,
		"sequence_id":           row.SequenceID,
	}
	detailIDs := keywordDetailColumnIDsForRow(row)
	lines := make([]string, 0, len(detailIDs)+len(row.ExtraColumns)+2)
	for _, id := range detailIDs {
		if id == "protein_id" && strings.TrimSpace(values[id]) == "" {
			continue
		}
		lines = append(lines, ColumnDetailLabel(id, ColumnDisplayOptions{})+": "+displayPreviewValue(values[id]))
	}
	if len(row.ExtraColumns) > 0 {
		keys := make([]string, 0, len(row.ExtraColumns))
		for key := range row.ExtraColumns {
			if keywordExtraDetailHidden(key) {
				continue
			}
			keys = append(keys, key)
		}
		sort.Strings(keys)
		if len(keys) > 0 {
			lines = append(lines, "", "extra_columns:")
			for _, key := range keys {
				lines = append(lines, ColumnDetailLabel(key, ColumnDisplayOptions{})+": "+displayPreviewValue(row.ExtraColumns[key]))
			}
		}
	}
	return strings.Join(lines, "\n")
}

func keywordRowDetailPages(row model.KeywordResultRow) []tui.DetailPage {
	values := map[string]string{
		"source_database":       row.SourceDatabase,
		"search_term":           row.SearchTerm,
		"search_type":           row.SearchType,
		"label_name":            keywordLabelName(row),
		"labelname_type":        strings.TrimSpace(row.LabelNameType),
		"phgo_alias":            keywordPhgoAliases(row),
		"gene_locus":            row.GeneLocus,
		"protein_id":            row.ProteinID,
		"transcript":            row.TranscriptID,
		"gene_identifier":       row.GeneIdentifier,
		"genome":                row.Genome,
		"location":              row.Location,
		"alias":                 row.Aliases,
		"symbols":               row.Symbols,
		"synonyms":              row.Synonyms,
		"uniprot":               row.UniProt,
		"description":           row.Description,
		"comments":              row.Comments,
		"auto_define":           row.AutoDefine,
		"gene_report_url":       row.GeneReportURL,
		"sequence_header_label": row.SequenceHeaderLabel,
		"sequence_id":           row.SequenceID,
	}
	include := func(id string) bool {
		if id == "protein_id" && strings.TrimSpace(values[id]) == "" {
			return false
		}
		return true
	}
	label := func(id string) string {
		return ColumnDetailLabel(id, ColumnDisplayOptions{})
	}
	display := func(id string, value string) string {
		return displayPreviewValue(value)
	}
	sourceIDs := []string{"search_term", "search_type", "gene_locus", "label_name", "labelname_type", "phgo_alias", "protein_id", "transcript", "gene_identifier", "genome", "location", "description", "comments", "auto_define", "gene_report_url"}
	annotationIDs := []string{"alias", "symbols", "synonyms", "uniprot", "sequence_header_label", "sequence_id"}
	pages := make([]tui.DetailPage, 0, 4)
	pages = appendDetailPageIfNotEmpty(pages, detailPageFromIDs("Source", sourceIDs, values, label, display, include))
	pages = appendDetailPageIfNotEmpty(pages, detailPageFromIDs("Annotation", annotationIDs, values, label, display, include))
	pages = appendDetailPageIfNotEmpty(pages, keywordExtraDetailPage(row))
	if fasta := keywordInlineDetailFASTA(row); fasta != "" {
		pages = append(pages, tui.DetailPage{Title: "FASTA", Items: []tui.DetailItem{detailFASTALoadedItem(fasta)}})
	} else {
		pages = append(pages, tui.DetailPage{Title: "FASTA", Items: []tui.DetailItem{detailFASTALoadItem()}})
	}
	return pages
}

func blastRowDetail(row model.BlastResultRow) string {
	values := map[string]string{
		"source_database":                          row.SourceDatabase,
		"blast_program":                            row.BlastProgram,
		"label_name":                               blastLabelName(row),
		"labelname_type":                           strings.TrimSpace(row.LabelNameType),
		"phgo_alias":                               strings.TrimSpace(row.PhgoAliases),
		"blast_labelname":                          strings.TrimSpace(row.BlastLabelName),
		"blast_geneid":                             strings.TrimSpace(row.BlastGeneID),
		"hit_number":                               fmt.Sprintf("%d", row.HitNumber),
		"hsp_number":                               fmt.Sprintf("%d", row.HSPNumber),
		"protein":                                  row.Protein,
		"subject_id":                               firstNonEmptyText(row.SubjectID, row.Protein),
		"species":                                  row.Species,
		"e_value":                                  row.EValue,
		"percent_identity":                         fmt.Sprintf("%.2f", row.PercentIdentity),
		"uniprot_accession":                        strings.TrimSpace(row.UniProtAccession),
		"uniprot_entry_name":                       strings.TrimSpace(row.UniProtEntryName),
		"uniprot_reviewed":                         strings.TrimSpace(row.UniProtReviewed),
		"uniprot_protein_name":                     strings.TrimSpace(row.UniProtProteinName),
		"uniprot_gene_names":                       strings.TrimSpace(row.UniProtGeneNames),
		"uniprot_organism":                         strings.TrimSpace(row.UniProtOrganism),
		"uniprot_organism_id":                      strings.TrimSpace(row.UniProtOrganismID),
		"uniprot_keywords":                         strings.TrimSpace(row.UniProtKeywords),
		"uniprot_ec":                               strings.TrimSpace(row.UniProtEC),
		"uniprot_go":                               strings.TrimSpace(row.UniProtGO),
		"uniprot_go_ids":                           strings.TrimSpace(row.UniProtGOIDs),
		"uniprot_function":                         strings.TrimSpace(row.UniProtFunction),
		"uniprot_catalytic_activity":               strings.TrimSpace(row.UniProtCatalyticActivity),
		"uniprot_pathway":                          strings.TrimSpace(row.UniProtPathway),
		"uniprot_subcellular_location":             strings.TrimSpace(row.UniProtSubcellularLocation),
		"uniprot_protein_existence":                strings.TrimSpace(row.UniProtProteinExistence),
		"uniprot_annotation_score":                 strings.TrimSpace(row.UniProtAnnotationScore),
		"uniprot_fragment":                         strings.TrimSpace(row.UniProtFragment),
		"uniprot_sequence_caution":                 strings.TrimSpace(row.UniProtSequenceCaution),
		"uniprot_pfam":                             strings.TrimSpace(row.UniProtPfam),
		"uniprot_interpro":                         strings.TrimSpace(row.UniProtInterPro),
		"uniprot_domain":                           strings.TrimSpace(row.UniProtDomain),
		"uniprot_region":                           strings.TrimSpace(row.UniProtRegion),
		"uniprot_motif":                            strings.TrimSpace(row.UniProtMotif),
		"uniprot_active_site":                      strings.TrimSpace(row.UniProtActiveSite),
		"uniprot_binding_site":                     strings.TrimSpace(row.UniProtBindingSite),
		"uniprot_alphafolddb":                      strings.TrimSpace(row.UniProtAlphaFoldDB),
		"uniprot_pdb":                              strings.TrimSpace(row.UniProtPDB),
		"phgo_motif_matches":                       strings.TrimSpace(row.PhgoMotifMatches),
		"interpro_entry_name":                      strings.TrimSpace(row.InterProEntryName),
		"interpro_entry_type":                      strings.TrimSpace(row.InterProEntryType),
		"interpro_coverage_percent":                strings.TrimSpace(row.InterProCoveragePercent),
		"interpro_match_regions":                   strings.TrimSpace(row.InterProMatchRegions),
		"interpro_accessions":                      strings.TrimSpace(row.InterProAccessions),
		"interpro_signature_accessions":            strings.TrimSpace(row.InterProSignatureAccessions),
		"interpro_pfam_accessions":                 strings.TrimSpace(row.InterProPfamAccessions),
		"interpro_entry_name_comparison":           strings.TrimSpace(row.InterProEntryNameComparison),
		"interpro_entry_type_comparison":           strings.TrimSpace(row.InterProEntryTypeComparison),
		"interpro_coverage_comparison":             strings.TrimSpace(row.InterProCoverageComparison),
		"interpro_match_regions_comparison":        strings.TrimSpace(row.InterProMatchRegionsComparison),
		"interpro_accessions_comparison":           strings.TrimSpace(row.InterProAccessionsComparison),
		"interpro_signature_accessions_comparison": strings.TrimSpace(row.InterProSignatureAccessionsComparison),
		"interpro_pfam_accessions_comparison":      strings.TrimSpace(row.InterProPfamAccessionsComparison),
		"target_uniprot_canonical_length_percent":  strings.TrimSpace(row.TargetUniProtCanonicalLengthPercent),
		"align_query_length_percent":               blastAlignQueryLengthPercent(row),
		"target_length":                            fmt.Sprintf("%d", row.TargetLength),
		"align_len":                                fmt.Sprintf("%d", row.AlignLength),
		"strands":                                  row.Strands,
		"query_id":                                 row.QueryID,
		"query_from":                               fmt.Sprintf("%d", row.QueryFrom),
		"query_to":                                 fmt.Sprintf("%d", row.QueryTo),
		"target_from":                              fmt.Sprintf("%d", row.TargetFrom),
		"target_to":                                fmt.Sprintf("%d", row.TargetTo),
		"bitscore":                                 fmt.Sprintf("%.2f", row.Bitscore),
		"mismatches":                               fmt.Sprintf("%d", row.Mismatches),
		"gap_openings":                             fmt.Sprintf("%d", row.GapOpenings),
		"identical":                                fmt.Sprintf("%d", row.Identical),
		"positives":                                fmt.Sprintf("%d", row.Positives),
		"gaps":                                     fmt.Sprintf("%d", row.Gaps),
		"query_length":                             fmt.Sprintf("%d", row.QueryLength),
		"uniprot_canonical_length":                 strings.TrimSpace(row.UniProtCanonicalLength),
		"jbrowse_name":                             row.JBrowseName,
		"target_id":                                fmt.Sprintf("%d", row.TargetID),
		"sequence_id":                              row.SequenceID,
		"transcript_id":                            row.TranscriptID,
		"defline":                                  row.Defline,
		"gene_report_url":                          row.GeneReportURL,
	}
	ids := blastDetailColumnIDsForRow(row)
	lines := make([]string, 0, len(ids))
	for _, id := range ids {
		lines = append(lines, blastDetailLabel(id, row)+": "+blastDetailDisplayValue(id, row, values[id]))
	}
	return strings.Join(lines, "\n")
}

func blastRowDetailPages(row model.BlastResultRow) []tui.DetailPage {
	queryRef := model.BlastResultRow{}
	if row.QueryReferenceData != nil {
		queryRef = *row.QueryReferenceData
	}
	values := map[string]string{
		"source_database":                         row.SourceDatabase,
		"blast_program":                           row.BlastProgram,
		"label_name":                              blastLabelName(row),
		"labelname_type":                          strings.TrimSpace(row.LabelNameType),
		"phgo_alias":                              strings.TrimSpace(row.PhgoAliases),
		"blast_labelname":                         strings.TrimSpace(row.BlastLabelName),
		"blast_geneid":                            strings.TrimSpace(row.BlastGeneID),
		"hit_number":                              fmt.Sprintf("%d", row.HitNumber),
		"hsp_number":                              fmt.Sprintf("%d", row.HSPNumber),
		"protein":                                 row.Protein,
		"subject_id":                              firstNonEmptyText(row.SubjectID, row.Protein),
		"species":                                 row.Species,
		"e_value":                                 row.EValue,
		"percent_identity":                        fmt.Sprintf("%.2f", row.PercentIdentity),
		"uniprot_accession":                       strings.TrimSpace(row.UniProtAccession),
		"uniprot_entry_name":                      strings.TrimSpace(row.UniProtEntryName),
		"uniprot_reviewed":                        strings.TrimSpace(row.UniProtReviewed),
		"uniprot_protein_name":                    strings.TrimSpace(row.UniProtProteinName),
		"uniprot_gene_names":                      strings.TrimSpace(row.UniProtGeneNames),
		"uniprot_organism":                        strings.TrimSpace(row.UniProtOrganism),
		"uniprot_organism_id":                     strings.TrimSpace(row.UniProtOrganismID),
		"uniprot_keywords":                        strings.TrimSpace(row.UniProtKeywords),
		"uniprot_ec":                              strings.TrimSpace(row.UniProtEC),
		"uniprot_go":                              strings.TrimSpace(row.UniProtGO),
		"uniprot_go_ids":                          strings.TrimSpace(row.UniProtGOIDs),
		"uniprot_function":                        strings.TrimSpace(row.UniProtFunction),
		"uniprot_catalytic_activity":              strings.TrimSpace(row.UniProtCatalyticActivity),
		"uniprot_pathway":                         strings.TrimSpace(row.UniProtPathway),
		"uniprot_subcellular_location":            strings.TrimSpace(row.UniProtSubcellularLocation),
		"uniprot_protein_existence":               strings.TrimSpace(row.UniProtProteinExistence),
		"uniprot_annotation_score":                strings.TrimSpace(row.UniProtAnnotationScore),
		"uniprot_fragment":                        strings.TrimSpace(row.UniProtFragment),
		"uniprot_sequence_caution":                strings.TrimSpace(row.UniProtSequenceCaution),
		"uniprot_pfam":                            strings.TrimSpace(row.UniProtPfam),
		"uniprot_interpro":                        strings.TrimSpace(row.UniProtInterPro),
		"uniprot_domain":                          strings.TrimSpace(row.UniProtDomain),
		"uniprot_region":                          strings.TrimSpace(row.UniProtRegion),
		"uniprot_motif":                           strings.TrimSpace(row.UniProtMotif),
		"uniprot_active_site":                     strings.TrimSpace(row.UniProtActiveSite),
		"uniprot_binding_site":                    strings.TrimSpace(row.UniProtBindingSite),
		"uniprot_alphafolddb":                     strings.TrimSpace(row.UniProtAlphaFoldDB),
		"uniprot_pdb":                             strings.TrimSpace(row.UniProtPDB),
		"phgo_motif_matches":                      strings.TrimSpace(row.PhgoMotifMatches),
		"interpro_entry_name":                     strings.TrimSpace(row.InterProEntryName),
		"interpro_entry_type":                     strings.TrimSpace(row.InterProEntryType),
		"interpro_coverage_percent":               strings.TrimSpace(row.InterProCoveragePercent),
		"interpro_match_regions":                  strings.TrimSpace(row.InterProMatchRegions),
		"interpro_accessions":                     strings.TrimSpace(row.InterProAccessions),
		"interpro_signature_accessions":           strings.TrimSpace(row.InterProSignatureAccessions),
		"interpro_pfam_accessions":                strings.TrimSpace(row.InterProPfamAccessions),
		"target_uniprot_canonical_length_percent": strings.TrimSpace(row.TargetUniProtCanonicalLengthPercent),
		"align_query_length_percent":              blastAlignQueryLengthPercent(row),
		"target_length":                           fmt.Sprintf("%d", row.TargetLength),
		"align_len":                               fmt.Sprintf("%d", row.AlignLength),
		"strands":                                 row.Strands,
		"query_id":                                row.QueryID,
		"query_from":                              fmt.Sprintf("%d", row.QueryFrom),
		"query_to":                                fmt.Sprintf("%d", row.QueryTo),
		"target_from":                             fmt.Sprintf("%d", row.TargetFrom),
		"target_to":                               fmt.Sprintf("%d", row.TargetTo),
		"bitscore":                                fmt.Sprintf("%.2f", row.Bitscore),
		"mismatches":                              fmt.Sprintf("%d", row.Mismatches),
		"gap_openings":                            fmt.Sprintf("%d", row.GapOpenings),
		"identical":                               fmt.Sprintf("%d", row.Identical),
		"positives":                               fmt.Sprintf("%d", row.Positives),
		"gaps":                                    fmt.Sprintf("%d", row.Gaps),
		"query_length":                            fmt.Sprintf("%d", row.QueryLength),
		"uniprot_canonical_length":                strings.TrimSpace(row.UniProtCanonicalLength),
		"jbrowse_name":                            row.JBrowseName,
		"target_id":                               fmt.Sprintf("%d", row.TargetID),
		"sequence_id":                             row.SequenceID,
		"transcript_id":                           row.TranscriptID,
		"defline":                                 row.Defline,
		"gene_report_url":                         row.GeneReportURL,
	}
	label := func(id string) string {
		return blastDetailLabel(id, row)
	}
	display := func(id string, value string) string {
		return blastDetailDisplayValue(id, row, value)
	}
	pages := make([]tui.DetailPage, 0, 5)
	pages = appendDetailPageIfNotEmpty(pages, detailPageFromIDs("Source", blastRowPrimaryDetailIDs(row), values, label, display, nil))
	pages = append(pages, tui.DetailPage{Title: "Query Metadata", Items: []tui.DetailItem{
		{Label: "query label_name", Value: displayPreviewValue(row.QueryLabelName)},
		{Label: "query phgo_alias", Value: displayPreviewValue(row.QueryPhgoAliases)},
		{Label: "query sequence data", Value: displayPreviewValue(row.QuerySequence)},
		{Label: "query geneid", Value: displayPreviewValue(row.QueryGeneID)},
		{Label: "query protein_id", Value: displayPreviewValue(row.QueryProteinID)},
		{Label: "query transcript", Value: displayPreviewValue(row.QueryTranscriptID)},
		{Label: "query source_database", Value: displayPreviewValue(row.QuerySourceDatabase)},
		{Label: "query organism", Value: displayPreviewValue(row.QueryOrganism)},
		{Label: "query annotation", Value: displayPreviewValue(row.QueryAnnotation)},
		{Label: "query UniProt accession", Value: displayPreviewValue(row.QueryUniProtAccession)},
		{Label: "query UniProt entry name", Value: displayPreviewValue(queryRef.UniProtEntryName)},
		{Label: "query UniProt reviewed", Value: displayPreviewValue(queryRef.UniProtReviewed)},
		{Label: "query UniProt protein name", Value: displayPreviewValue(queryRef.UniProtProteinName)},
		{Label: "query UniProt gene names", Value: displayPreviewValue(queryRef.UniProtGeneNames)},
		{Label: "query UniProt organism", Value: displayPreviewValue(queryRef.UniProtOrganism)},
		{Label: "query UniProt organism ID", Value: displayPreviewValue(queryRef.UniProtOrganismID)},
		{Label: "query UniProt keywords", Value: displayPreviewValue(queryRef.UniProtKeywords)},
		{Label: "query UniProt EC", Value: displayPreviewValue(queryRef.UniProtEC)},
		{Label: "query UniProt GO", Value: displayPreviewValue(queryRef.UniProtGO)},
		{Label: "query UniProt GO IDs", Value: displayPreviewValue(queryRef.UniProtGOIDs)},
		{Label: "query UniProt function", Value: displayPreviewValue(queryRef.UniProtFunction)},
		{Label: "query UniProt catalytic activity", Value: displayPreviewValue(queryRef.UniProtCatalyticActivity)},
		{Label: "query UniProt pathway", Value: displayPreviewValue(queryRef.UniProtPathway)},
		{Label: "query UniProt subcellular location", Value: displayPreviewValue(queryRef.UniProtSubcellularLocation)},
		{Label: "query UniProt protein existence", Value: displayPreviewValue(queryRef.UniProtProteinExistence)},
		{Label: "query UniProt annotation score", Value: displayPreviewValue(queryRef.UniProtAnnotationScore)},
		{Label: "query UniProt fragment", Value: displayPreviewValue(queryRef.UniProtFragment)},
		{Label: "query UniProt sequence caution", Value: displayPreviewValue(queryRef.UniProtSequenceCaution)},
		{Label: "query UniProt Pfam", Value: displayPreviewValue(queryRef.UniProtPfam)},
		{Label: "query UniProt InterPro", Value: displayPreviewValue(queryRef.UniProtInterPro)},
		{Label: "query UniProt domain", Value: displayPreviewValue(queryRef.UniProtDomain)},
		{Label: "query UniProt region", Value: displayPreviewValue(queryRef.UniProtRegion)},
		{Label: "query UniProt motif", Value: displayPreviewValue(queryRef.UniProtMotif)},
		{Label: "query UniProt active site", Value: displayPreviewValue(queryRef.UniProtActiveSite)},
		{Label: "query UniProt binding site", Value: displayPreviewValue(queryRef.UniProtBindingSite)},
		{Label: "query UniProt AlphaFoldDB", Value: displayPreviewValue(queryRef.UniProtAlphaFoldDB)},
		{Label: "query UniProt PDB", Value: displayPreviewValue(queryRef.UniProtPDB)},
		{Label: "query motif matches", Value: displayPreviewValue(row.QueryMotifMatches)},
		{Label: "query InterPro entry name", Value: displayPreviewValue(row.QueryInterProEntryName)},
		{Label: "query InterPro entry type", Value: displayPreviewValue(row.QueryInterProEntryType)},
		{Label: "query InterPro coverage (%)", Value: displayPreviewValue(row.QueryInterProCoveragePercent)},
		{Label: "query InterPro match regions", Value: displayPreviewValue(row.QueryInterProMatchRegions)},
		{Label: "query InterPro accessions", Value: displayPreviewValue(row.QueryInterProAccessions)},
		{Label: "query InterPro signature accessions", Value: displayPreviewValue(row.QueryInterProSignatureAccessions)},
		{Label: "query InterPro Pfam accessions", Value: displayPreviewValue(row.QueryInterProPfamAccessions)},
		{Label: "query sequence", Value: displayPreviewValue(row.QueryID)},
		{Label: "query length", Value: fmt.Sprintf("%d", row.QueryLength)},
		{Label: "query from", Value: fmt.Sprintf("%d", row.QueryFrom)},
		{Label: "query to", Value: fmt.Sprintf("%d", row.QueryTo)},
	}})
	if row.UniProtReferenceEnabled {
		pages = appendDetailPageIfNotEmpty(pages, detailPageFromIDs("UniProt", blastDetailUniProtColumnIDs, values, label, display, nil))
	}
	if row.InterProReferenceEnabled {
		pages = appendDetailPageIfNotEmpty(pages, detailPageFromIDs("InterPro", blastDetailInterProColumnIDs, values, label, display, nil))
	}
	pages = append(pages, tui.DetailPage{Title: "FASTA", Items: []tui.DetailItem{detailFASTALoadItem()}})
	return pages
}

func blastInterProComparisonColor(row model.BlastResultRow, id string) tcell.Color {
	value := ""
	switch id {
	case "interpro_entry_name":
		value = row.InterProEntryNameComparison
	case "interpro_entry_type":
		value = row.InterProEntryTypeComparison
	case "interpro_coverage_percent":
		value = row.InterProCoverageComparison
	case "interpro_match_regions":
		value = row.InterProMatchRegionsComparison
	case "interpro_accessions":
		value = row.InterProAccessionsComparison
	case "interpro_signature_accessions":
		value = row.InterProSignatureAccessionsComparison
	case "interpro_pfam_accessions":
		value = row.InterProPfamAccessionsComparison
	}
	switch value {
	case "green":
		return tcell.ColorGreen
	case "yellow":
		return tcell.ColorYellow
	case "red":
		return tcell.ColorRed
	}
	return tcell.ColorDefault
}

func blastDetailDisplayValue(id string, row model.BlastResultRow, value string) string {
	if blastColumnIsUniProtReference(id) && !blastRowHasUniProtData(row) {
		return ""
	}
	if blastColumnIsInterProReference(id) && !blastRowHasInterProData(row) {
		return ""
	}
	return displayPreviewValue(value)
}

func blastDetailLabel(id string, row model.BlastResultRow) string {
	return ColumnDetailLabel(id, ColumnDisplayOptions{DatabaseDisplay: databaseDisplayNameForRows([]model.BlastResultRow{row})})
}

func displayPreviewValue(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "~"
	}
	return value
}

func sanitizeFileName(value string) string {
	value = strings.TrimSpace(value)
	value = invalidFileNameChars.ReplaceAllString(value, "_")
	value = strings.Trim(value, ". ")
	return value
}

func looksLikeURL(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	if strings.Contains(value, "://") {
		parsed, err := url.Parse(value)
		return err == nil && parsed.Host != ""
	}
	if strings.Contains(value, "phytozome-next.jgi.doe.gov/") {
		parsed, err := url.Parse("https://" + value)
		return err == nil && parsed.Host != ""
	}
	return false
}
