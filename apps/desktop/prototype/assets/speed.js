window.speedStudy = (() => {
  const paths={
    cost:'M14.4 8.3c-.4-1-1.5-1.4-2.6-1.4-3.1 0-3.9 3.5.2 4.6s3.5 5 .1 5c-1.4 0-2.5-.5-2.9-1.6M12 5.2v1.5m0 10v1.7M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0',
    collapse:'M3 21l7-7m-7 0h7v7M21 3l-7 7m0-7v7h7',expand:'M3 21l7-7m-7 0v7h7M21 3l-7 7m7 0V3h-7',
    new:'M12 5H5a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-7M17 3l4 4-10 10-5 1 1-5z',
    search:'M17 10a7 7 0 1 1-14 0 7 7 0 0 1 14 0M15 15l6 6',filter:'M4 6h16M7 12h10m-7 6h4',
    folder:'M3 7V5h7l2 3h9v11H3z',right:'M9 5l7 7-7 7',sort:'M4 5h11m-11 6h8M4 17h5m10-11v14m-4-4 4 4 4-4',
    settings:'M10 3h4l.6 2.3 2.2.9 2.1-1.1 2 3.5-1.8 1.6v2.4l1.8 1.6-2 3.5-2.1-1.1-2.2.9L14 21h-4l-.6-2.5-2.2-.9-2.1 1.1-2-3.5 1.8-1.6v-2.4L3.1 8.6l2-3.5 2.1 1.1 2.2-.9zM15 12a3 3 0 1 1-6 0 3 3 0 1 1 6 0',
    moon:'M20.7 14.4A9 9 0 0 1 9.6 3.3c-2.1 6.1 4.7 13.1 11.1 11.1Z',
    sun:'M17 12a5 5 0 1 1-10 0 5 5 0 0 1 10 0M12 2v2m0 16v2M2 12h2m16 0h2M5 5l1.5 1.5m11 11L19 19M5 19l1.5-1.5m11-11L19 5',
    file:'M6 3h8l4 4v14H6zM14 3v5h4M9 12h6m-6 4h4',
    command:'M4 6l6 6-6 6m8 0h8',web:'M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0M3 12h18M12 3q-8 9 0 18 8-9 0-18',
    edit:'M15 5l4 4M4 20l4-1L21 6l-4-4L4 15z',prompt:'M4 5h16v12H9l-5 4zM8 9h8m-8 4h5',
    history:'M3 5v6h6m-5 0a8.5 8.5 0 1 1 1 6M12 8v5l3 2',output:'M3 6h18M3 12h14M3 18h9',
    tools:'M14 4a5 5 0 0 0-5.4 6L3 16a3 3 0 0 0 4.3 4.1L13 14a5 5 0 0 0 7-6l-4 3-4-4z',
    setup:'M5 3h14v18H5zM9 7h6m-6 5h6m-6 5h3',refresh:'M3 10a9 9 0 0 1 16-4l2 3m0-5v5h-5M21 14a9 9 0 0 1-16 4l-2-3m0 5v-5h5',
    info:'M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0M12 11v5m0-9v.4',
    down:'M4 7l6 6 4-4 6 7m0-6v6h-6',up:'M4 17l6-6 4 4 6-7m0 6V8h-6',
    mcp:'M8 3v6m8-6v6m-12 0h16q0 9-8 9T4 9m8 9v4'
  }
  function icon(key,klass=''){return `<svg aria-hidden="true" class="icon ${klass}" viewBox="0 0 24 24"><path d="${paths[key]}"/></svg>`}
  return { $: selector => document.querySelector(selector), paths, icon }
})()
