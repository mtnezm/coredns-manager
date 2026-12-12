<script>
  import { onMount, onDestroy } from 'svelte';
  import { EditorState, Compartment } from '@codemirror/state';
  import { EditorView, keymap, lineNumbers, highlightActiveLine, highlightActiveLineGutter, drawSelection } from '@codemirror/view';
  import { defaultKeymap, history, historyKeymap, indentWithTab } from '@codemirror/commands';
  import { StreamLanguage, syntaxHighlighting, HighlightStyle, bracketMatching, indentUnit } from '@codemirror/language';
  import { searchKeymap, highlightSelectionMatches } from '@codemirror/search';
  import { tags as t } from '@lezer/highlight';

  let { value = $bindable(''), readonly = true, kind = 'corefile' } = $props();
  let el;
  let view;
  const ro = new Compartment();

  const ipRe = /^(?:\d{1,3}\.){3}\d{1,3}(?:\/\d+)?|^[0-9a-f]*:[0-9a-f:]+/i;

  // Corefile: first word on a line is a plugin/directive; top-level words are server keys.
  const corefile = StreamLanguage.define({
    startState: () => ({ depth: 0, first: true }),
    token(stream, st) {
      if (stream.sol()) st.first = true;
      if (stream.eatSpace()) return null;
      if (stream.match('#')) {
        stream.skipToEnd();
        return 'comment';
      }
      if (stream.match('{')) {
        st.depth++;
        return 'brace';
      }
      if (stream.match('}')) {
        st.depth = Math.max(0, st.depth - 1);
        return 'brace';
      }
      if (stream.match(/^"(?:[^"\\]|\\.)*"?/)) return 'string';
      if (stream.match(/^\{\$[A-Z0-9_]+\}/)) return 'variableName.special';
      const first = st.first;
      st.first = false;
      if (stream.match(ipRe)) return 'number';
      if (stream.match(/^[^\s{}#]+/)) {
        const w = stream.current();
        if (st.depth === 0) return w.startsWith('(') ? 'labelName' : 'heading';
        if (first) return w === 'import' ? 'keyword.special' : 'keyword';
        if (/^\d+[smhd]?$/.test(w)) return 'number';
        if (/^(tls|https|grpc|quic):\/\//.test(w)) return 'url';
        return null;
      }
      stream.next();
      return null;
    },
  });

  // RFC 1035 zone files
  const zone = StreamLanguage.define({
    token(stream) {
      if (stream.eatSpace()) return null;
      if (stream.match(';')) {
        stream.skipToEnd();
        return 'comment';
      }
      if (stream.match(/^\$[A-Z]+/)) return 'keyword.special';
      if (stream.match(/^"(?:[^"\\]|\\.)*"?/)) return 'string';
      if (stream.match(/^(SOA|NS|A|AAAA|CNAME|MX|TXT|SRV|PTR|CAA|IN)\b/)) return 'keyword';
      if (stream.match(ipRe)) return 'number';
      if (stream.match(/^\d+\b/)) return 'number';
      if (stream.match(/^[()]/)) return 'brace';
      if (stream.match(/^[^\s;()]+/)) return stream.column() === 0 ? 'heading' : null;
      stream.next();
      return null;
    },
  });

  const highlight = HighlightStyle.define([
    { tag: t.comment, color: '#71717a', fontStyle: 'italic' },
    { tag: t.keyword, color: '#7dd3fc' },
    { tag: t.special(t.keyword), color: '#c4b5fd' },
    { tag: t.heading, color: '#6ee7b7', fontWeight: '600' },
    { tag: t.labelName, color: '#c4b5fd', fontWeight: '600' },
    { tag: t.number, color: '#fcd34d' },
    { tag: t.string, color: '#fda4af' },
    { tag: t.url, color: '#f9a8d4' },
    { tag: t.brace, color: '#a1a1aa' },
    { tag: t.special(t.variableName), color: '#fdba74' },
  ]);

  const theme = EditorView.theme(
    {
      '&': { backgroundColor: 'transparent', color: '#e4e4e7' },
      '.cm-content': { caretColor: '#34d399', padding: '10px 0' },
      '.cm-gutters': { backgroundColor: 'transparent', color: '#52525b', border: 'none', paddingRight: '6px' },
      '.cm-activeLine': { backgroundColor: 'rgba(255,255,255,0.03)' },
      '.cm-activeLineGutter': { backgroundColor: 'transparent', color: '#a1a1aa' },
      '.cm-selectionBackground, &.cm-focused .cm-selectionBackground, ::selection': { backgroundColor: 'rgba(52,211,153,0.22) !important' },
      '.cm-cursor': { borderLeftColor: '#34d399' },
      '.cm-matchingBracket': { backgroundColor: 'rgba(255,255,255,0.08)', outline: 'none' },
      '.cm-searchMatch': { backgroundColor: 'rgba(250,204,21,0.25)' },
      '.cm-panels': { backgroundColor: '#18181b', color: '#e4e4e7', borderTop: '1px solid rgba(255,255,255,0.08)' },
      '.cm-panels input, .cm-panels button': { fontSize: '12px' },
    },
    { dark: true }
  );

  onMount(() => {
    view = new EditorView({
      parent: el,
      state: EditorState.create({
        doc: value,
        extensions: [
          lineNumbers(),
          highlightActiveLine(),
          highlightActiveLineGutter(),
          drawSelection(),
          history(),
          bracketMatching(),
          highlightSelectionMatches(),
          indentUnit.of('  '),
          keymap.of([...defaultKeymap, ...historyKeymap, ...searchKeymap, indentWithTab]),
          kind === 'zone' ? zone : kind === 'corefile' ? corefile : [],
          syntaxHighlighting(highlight),
          theme,
          ro.of([EditorState.readOnly.of(readonly), EditorView.editable.of(!readonly)]),
          EditorView.updateListener.of((u) => {
            if (u.docChanged) value = u.state.doc.toString();
          }),
        ],
      }),
    });
  });

  onDestroy(() => view?.destroy());

  // external value changes (file switch, reload)
  $effect(() => {
    const v = value;
    if (view && v !== view.state.doc.toString()) view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: v } });
  });
  $effect(() => {
    const r = readonly;
    view?.dispatch({ effects: ro.reconfigure([EditorState.readOnly.of(r), EditorView.editable.of(!r)]) });
  });
</script>

<div bind:this={el} class="h-full min-h-[300px]"></div>
