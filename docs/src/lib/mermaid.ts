// Draws a page's Mermaid diagrams. Markdown leaves ```mermaid blocks as plain
// text (syntaxHighlight.excludeLangs in astro.config.ts); this replaces each
// with its diagram. Mermaid loads only on a page that has one.
//
// The diagrams take their colors from the design tokens through CSS (Mermaid's
// own theme variables accept only hex colors), so they follow the light and
// dark themes without drawing again. Fills are opaque tokens, so a line never
// shows through a box. The CSS covers the four kinds the docs use: flowcharts,
// sequence diagrams, state diagrams and entity relationship diagrams. Give
// another kind its rules here before a page first uses it.
const themeCSS = `
  .label, .nodeLabel, .edgeLabel, text { color: var(--text); fill: var(--text); }
  .edgeLabel, .edgeLabel :is(p, rect), .labelBkg { background-color: var(--bg); fill: var(--bg); }
  .marker, marker path { fill: var(--text-muted); stroke: var(--text-muted); }
  marker circle { fill: var(--bg); stroke: var(--text-muted); }

  /* Flowcharts, and the boxes of state diagrams, which draw like them */
  .node :is(rect, circle, ellipse, polygon, path) { fill: var(--surface); stroke: var(--border-strong); }
  .cluster rect { fill: var(--bg-subtle); stroke: var(--border); }
  .cluster-label .nodeLabel { color: var(--text-muted); }
  .flowchart-link, .transition { stroke: var(--text-muted); }

  /* Sequence diagrams */
  :is(rect, path).actor { fill: var(--surface); stroke: var(--border-strong); }
  text.actor, text.actor > tspan { fill: var(--text); stroke: none; }
  .actor-man :is(line, circle) { fill: var(--surface); stroke: var(--text-muted); }
  .actor-line { stroke: var(--border-strong); }
  .messageLine0, .messageLine1 { stroke: var(--text-muted); }
  :is([id$='-arrowhead'], [id$='-filled-head']) path { fill: var(--text-muted); stroke: var(--text-muted); }
  [id$='-crosshead'] path { fill: none; stroke: var(--text-muted); }
  .messageText { fill: var(--text); stroke: none; }
  .note { fill: var(--bg-subtle); stroke: var(--border-strong); }
  .noteText, .noteText > tspan { fill: var(--text); stroke: none; }
  .labelBox { fill: var(--bg-subtle); stroke: var(--border-strong); }
  :is(.labelText, .loopText, .sectionTitle), :is(.labelText, .loopText, .sectionTitle) > tspan { fill: var(--text-muted); stroke: none; }
  .loopLine { stroke: var(--border-strong); }
  :is(.activation0, .activation1, .activation2) { fill: var(--bg-subtle); stroke: var(--border-strong); }
  [id$='-sequencenumber'] circle { fill: var(--text-muted); stroke: var(--text-muted); }
  .sequenceNumber { fill: var(--bg); }

  /* State diagrams: the start is a dot of text, the end a ring around one, a
     composite state a box with its name in a band, a note a well. Mermaid's
     state styles are specific, so these rules repeat their selectors; the
     end is drawn as paths, found by Mermaid's id for it. */
  .node circle.state-start { fill: var(--text); stroke: var(--text); }
  .node[id*='_end-'] .outer-path > path:first-child { fill: var(--bg); stroke: none; }
  .node[id*='_end-'] .outer-path > path:nth-child(2) { fill: none; stroke: var(--text); }
  .node[id*='_end-'] .outer-path g path { fill: var(--text); stroke: var(--text); }
  .label div .edgeLabel { color: var(--text); }
  .statediagram-cluster rect.outer { fill: var(--bg-subtle); stroke: var(--border-strong); }
  .statediagram-cluster.statediagram-cluster .inner { fill: var(--bg); stroke: var(--border-strong); }
  .node.statediagram-note :is(rect, path) { fill: var(--bg-subtle); stroke: var(--border-strong); }
  .statediagram-note .nodeLabel { color: var(--text); }
  .note-edge { stroke: var(--border-strong); }

  /* Entity relationship diagrams: the ends of a relationship are lines and
     rings, never filled. */
  .relationshipLine { stroke: var(--text-muted); }
  .marker.er path { fill: none; }
  .entityBox, .er.entityBox { fill: var(--surface); stroke: var(--border-strong); }
  .row-rect-odd path, .row-rect-odd rect { fill: var(--surface); }
  .row-rect-even path, .row-rect-even rect { fill: var(--bg-subtle); }
  .relationshipLabelBox { fill: var(--bg); }
`;

async function draw(blocks: Element[]) {
	const { default: mermaid } = await import('mermaid');
	mermaid.initialize({
		startOnLoad: false,
		// The classic look: Mermaid 12's default, neo, adds shadows and gradients.
		look: 'classic',
		theme: 'base',
		themeCSS,
		fontFamily: "'Inter Variable', system-ui, sans-serif",
		themeVariables: { fontSize: '13px' }
	});
	for (const [i, code] of blocks.entries()) {
		const { svg } = await mermaid.render(`diagram-${i}`, code.textContent);
		const diagram = document.createElement('div');
		diagram.className = 'diagram';
		diagram.innerHTML = svg;
		code.parentElement!.replaceWith(diagram);
	}
}

/** Draws the page's diagrams. Mermaid loads only for a page that has one. */
export function drawDiagrams() {
	const blocks = [...document.querySelectorAll('pre > code.language-mermaid')];
	if (blocks.length > 0) void draw(blocks);
}
