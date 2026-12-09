// jsPDF's built-in fonts cover Latin text, not CJK/Greek/emoji. Preserve
// browser-shaped glyphs for those labels without rasterizing the whole scene.
export async function preserveUnicodePDFLabels(svg) {
  const ns = 'http://www.w3.org/2000/svg';
  for (const text of [...svg.querySelectorAll('text')]) {
    if (!/[^\x00-\xff]/u.test(text.textContent || '')) continue;
    const bounds = text.getBBox();
    if (!(bounds.width > 0 && bounds.height > 0)) continue;
    const x = bounds.x - 2, y = bounds.y - 2;
    const width = bounds.width + 4, height = bounds.height + 4;
    const scale = Math.min(3, 16384 / width, 16384 / height, Math.sqrt(2_000_000 / (width * height)));
    const fragment = document.createElementNS(ns, 'svg');
    fragment.setAttribute('width', String(width));
    fragment.setAttribute('height', String(height));
    fragment.setAttribute('viewBox', `${x} ${y} ${width} ${height}`);
    const clone = text.cloneNode(true), style = getComputedStyle(text);
    clone.removeAttribute('transform');
    for (const property of ['font-family', 'font-size', 'font-weight', 'font-style', 'font-variant', 'letter-spacing', 'word-spacing', 'text-anchor', 'dominant-baseline', 'fill', 'stroke', 'stroke-width', 'opacity']) {
      clone.style.setProperty(property, style.getPropertyValue(property));
    }
    fragment.appendChild(clone);
    const canvas = document.createElement('canvas');
    canvas.width = Math.max(1, Math.ceil(width * scale));
    canvas.height = Math.max(1, Math.ceil(height * scale));
    const url = URL.createObjectURL(new Blob([new XMLSerializer().serializeToString(fragment)], { type: 'image/svg+xml' }));
    try {
      const image = new Image();
      await new Promise((resolve, reject) => { image.onload = resolve; image.onerror = () => reject(new Error('PDF label rendering failed.')); image.src = url; });
      const context = canvas.getContext('2d');
      if (!context) throw new Error('PDF label rendering context is unavailable.');
      context.drawImage(image, 0, 0, canvas.width, canvas.height);
      const replacement = document.createElementNS(ns, 'image');
      for (const [name, value] of Object.entries({ x, y, width, height, href: canvas.toDataURL('image/png') })) replacement.setAttribute(name, String(value));
      if (text.hasAttribute('transform')) replacement.setAttribute('transform', text.getAttribute('transform'));
      text.replaceWith(replacement);
    } finally { URL.revokeObjectURL(url); canvas.width = canvas.height = 0; }
  }
}

// Split paint operations in document order while retaining their complete
// group ancestry (transforms, inherited styles and clipping). Definitions are
// shared by every batch; text/tspan and other complex elements stay atomic.
export async function renderPDFScene(doc, svg, options) {
  const operations = [], definitions = [];
  function collect(parent, ancestors) {
    for (const node of parent.children) {
      if (['defs', 'style', 'title', 'desc'].includes(node.localName)) { definitions.push(node.cloneNode(true)); continue; }
      if (node.localName === 'g') collect(node, [...ancestors, node]);
      else operations.push({ node, ancestors });
    }
  }
  collect(svg, []);
  const original = [...svg.childNodes];
  try {
    for (let offset = 0; offset < operations.length; offset += 512) {
      svg.replaceChildren(...definitions.map(node => node.cloneNode(true)));
      const groups = new Map();
      for (const { node, ancestors } of operations.slice(offset, offset + 512)) {
        let parent = svg;
        for (const ancestor of ancestors) {
          let group = groups.get(ancestor);
          if (!group) { group = ancestor.cloneNode(false); parent.appendChild(group); groups.set(ancestor, group); }
          parent = group;
        }
        parent.appendChild(node.cloneNode(true));
      }
      await doc.svg(svg, options);
      await new Promise(resolve => setTimeout(resolve, 0));
    }
  } finally { svg.replaceChildren(...original); }
}
