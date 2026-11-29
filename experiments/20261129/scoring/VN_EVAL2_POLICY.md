# VN-EVAL-2 — Locked scoring policy (Phase 18B)

**Status:** LOCKED before Phase 19 measurements.  
**Do not** change rules after seeing E-Notebook WER.

## Normalization
1. Unicode NFC  
2. Remove `>>`, non-special `[...]` tags, and speaker prefixes (`SPEAKER_00:`, …)  
3. Lower-case; **keep** Vietnamese tone marks  
4. Unify tone placement on oa/oe/uy (hoà→hòa)  
5. Strip punctuation to spaces; **keep digits as digits** (no verbalization in locked metric)  
6. Collapse whitespace  
7. Do **not** drop fillers; do **not** expand abbreviations  
8. Region convention tokens kept if present in GT: `[SIL] [MUSIC] [UNCLEAR] [NOISE] [OVERLAP]`

## Units
- WER: whitespace tokens after normalize (= Vietnamese syllables; no word segmentation)  
- CER: characters after normalize with spaces removed  
- WER = (S+D+I)/N_ref; if N_ref=0 report rate=null and raw I  
- Report H, S, D, I separately

## Multi-segment / micro-average
- Score each independent segment with the same aligner.  
- **Micro-averaged WER/CER** = Σ(S+D+I) / Σ(N_ref) over segments with N_ref>0.  
- Empty-reference segments are **excluded** from micro-average rate.  
- On empty reference: do **not** report ordinary WER; report `false_text_token_count` / `false_text_char_count` (hyp mass).

## Alignment
Primary aligner: `rapidfuzz.distance.Levenshtein.editops` (minimum-cost edit script).  
If multiple minimum-cost alignments exist, accept the editops sequence returned by RapidFuzz without secondary tie-break heuristics.  
Cross-check totals S+D+I and N with `jiwer.process_words` / `process_characters`.  
If S/D/I partitions differ at equal total cost, report RapidFuzz partition as official and note JiWER partition in crosscheck; **do not** pick the partition that minimizes WER for a preferred system.

## Paired draft vs upgrade
Count reference-indexed errors fixed / new / persisted; report insertion delta separately.

## Timing metrics (separate from WER)
- `RTF_ASR` = asr_processing_seconds / audio_duration_seconds  
- `RTF_task` = end_to_end_task_seconds / audio_duration_seconds  
- Do not infer content latency from PCM bytes sent alone  
- Realtime content latency only if synced `t_wall`↔`audio_s` marks exist; else **NOT MEASUREABLE**

## Failed runs
- `FAILED_INFRA` / crash / timeout: exclude from WER tables; retry ≤1 after cooldown.  
- Never discard a **completed** run solely because WER is poor.  
- Empty completed transcript with speech reference: keep and score (typically deletion-heavy).

## Out of scope for locked metric
- Number verbalization (sensitivity only, labeled EXPLORATORY)  
- Semantic summary quality (RQ3 functional only)

## Implementation
`vn_eval2.py` · unit tests `tests/test_vn_eval2.py` (synthetic; not E-Notebook results)
