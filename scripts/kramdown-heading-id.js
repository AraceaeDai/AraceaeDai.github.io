/* global hexo */
'use strict';

// Support Kramdown-style block heading IDs:
//   ## Heading Title
//   {:#custom-id}
hexo.extend.filter.register('after_post_render', (data) => {
  if (!data || !data.content) return data;

  // Case 1: {:#id} was rendered inside the same paragraph or next <p>{:#id}</p>
  data.content = data.content.replace(
    /<h([1-6])(?:\s+id="[^"]*")?([^>]*)>(?:<a\s+href="#[^"]*"([^>]*)><\/a>)?([\s\S]*?)<\/h\1>\s*<p>\s*\{:#([A-Za-z0-9_-]+)\}\s*<\/p>/g,
    (_match, level, hAttrs, aAttrs, inner, customId) => {
      const anchor = aAttrs !== undefined ? `<a href="#${customId}"${aAttrs}></a>` : '';
      return `<h${level} id="${customId}"${hAttrs}>${anchor}${inner}</h${level}>`;
    }
  );

  return data;
}, 5);
