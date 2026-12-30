<script lang="ts">
  import { parse, type Node } from '../lib/markdown';

  /** Without `onedit` it is only for reading. */
  let { source, empty, onedit }: { source: string; empty: string; onedit?: () => void } = $props();

  const tags = { p: 'p', ul: 'ul', ol: 'ol', li: 'li', quote: 'blockquote', em: 'em', strong: 'strong', del: 'del', a: 'a', h: 'h2', code: 'code', pre: 'pre', br: 'br', hr: 'hr' } as const;

  /** Builds elements one by one; text is only ever set as text. */
  function draw(into: HTMLElement, nodes: Node[]) {
    for (const node of nodes) {
      if (node.t === 'text') {
        into.append(node.v);
        continue;
      }
      // The page title is level 1, so headings in the text start at level 2.
      const el = document.createElement(node.t === 'h' ? `h${Math.min(4, node.level + 1)}` : tags[node.t]);
      if (node.t === 'code') el.textContent = node.v;
      else if (node.t === 'pre') el.appendChild(document.createElement('code')).textContent = node.v;
      else if ('c' in node) draw(el, node.c);
      if (node.t === 'a') {
        el.setAttribute('href', node.href);
        el.setAttribute('target', '_blank');
        el.setAttribute('rel', 'noopener noreferrer');
      }
      if (node.t === 'ol' && node.start !== 1) el.setAttribute('start', String(node.start));
      into.append(el);
    }
  }

  function markdown(value: string) {
    return (node: HTMLElement) => {
      node.textContent = '';
      if (value.trim()) draw(node, parse(value));
      else node.textContent = empty;
    };
  }

  // With a mouse a click starts editing. A tap does not: it is too easy to do while scrolling.
  function click(e: MouseEvent) {
    if ((e.target as HTMLElement).closest('a') || !window.getSelection()?.isCollapsed) return;
    if ((e as PointerEvent).pointerType === 'touch' || matchMedia('(pointer: coarse)').matches) return;
    onedit?.();
  }

  function key(e: KeyboardEvent) {
    if (e.key === 'Enter' && e.target === e.currentTarget) {
      e.preventDefault();
      onedit?.();
    }
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
<div
  class={["md", { "empty-text": !source.trim(), read: !onedit }]}
  role="group"
  tabindex={onedit ? 0 : undefined}
  aria-label={onedit ? 'Text. Press Enter to change it.' : 'Text'}
  {@attach markdown(source)}
  onclick={onedit && click}
  onkeydown={onedit && key}></div>
