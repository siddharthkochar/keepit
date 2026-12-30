<script lang="ts" module>
  // One set of drawings: 24 by 24 grid, same line width, shown at 20 px.
  const paths = {
    items: 'M4 4h7v7H4zM13 4h7v7h-7zM4 13h7v7H4zM13 13h7v7h-7z',
    video: 'M3 6h13v12H3zM16 10l5-3v10l-5-3',
    image: 'M4 4h16v16H4zM4 17l5-5 4 4 3-3 4 4M15.5 8.5h.01',
    article: 'M6 3h9l4 4v14H6zM9 11h7M9 15h7M9 7h3',
    note: 'M4 4h16v10l-6 6H4zM14 20v-6h6',
    tag: 'M3 3h8l10 10-8 8L3 11zM7.5 7.5h.01',
    trash: 'M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13M10 11v5M14 11v5',
    settings: 'M4 7h9M19 7h1M4 17h1M11 17h9M16 4a3 3 0 100 6 3 3 0 000-6zM8 14a3 3 0 100 6 3 3 0 000-6z',
    plus: 'M12 5v14M5 12h14',
    search: 'M11 4a7 7 0 100 14 7 7 0 000-14zM20 20l-4-4',
    more: 'M5 12h.01M12 12h.01M19 12h.01',
    back: 'M20 12H4M10 6l-6 6 6 6',
    share: 'M12 15V3M8 7l4-4 4 4M5 12v9h14v-9',
    external: 'M14 4h6v6M20 4l-9 9M18 14v6H4V6h6',
    edit: 'M4 20l1-5L16 4l4 4L9 19zM14 6l4 4',
    check: 'M4 12l5 5L20 6',
    select: 'M12 3a9 9 0 100 18 9 9 0 000-18zM8 12l3 3 5-6',
    download: 'M12 3v12M7 10l5 5 5-5M4 20h16',
    refresh: 'M20 12a8 8 0 11-2.3-5.6M20 3v5h-5',
    close: 'M6 6l12 12M18 6L6 18',
    warning: 'M12 3l10 18H2zM12 10v5M12 18h.01',
    lock: 'M5 11h14v10H5zM8 11V7a4 4 0 018 0v4',
    unlock: 'M5 11h14v10H5zM8 11V7a4 4 0 017.5-2',
    file: 'M6 3h9l4 4v14H6zM14 3v5h5',
    left: 'M15 5l-7 7 7 7',
    right: 'M9 5l7 7-7 7',
    people: 'M9 4a3.5 3.5 0 100 7 3.5 3.5 0 000-7zM3 20v-1.5A4.5 4.5 0 017.5 14h3a4.5 4.5 0 014.5 4.5V20M16 4.3a3.5 3.5 0 010 6.4M18 14.4a4.5 4.5 0 013 4.1V20',
  };
  export type IconName = keyof typeof paths;
</script>

<script lang="ts">
  let { name }: { name: IconName } = $props();
</script>

<svg class="icon" viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width={name === 'more' ? 2.8 : 1.75} stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" focusable="false"><path d={paths[name]} /></svg>
