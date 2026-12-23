# AraceaeDai 的笔记

[访问博客](https://araceaedai.github.io/)。本站使用 [Hexo](https://hexo.io/) 与 [Fluid](https://hexo.fluid-dev.com/) 主题构建，并通过 GitHub Actions 自动部署到 GitHub Pages。

## 本地预览

```sh
npm install
npm run server
```

## 发布新文章

在 `source/_posts/` 下新建 `YYYY-MM-DD-英文短名.md`（或运行 `npx hexo new "英文短名"`），填写文件头的 `title`、`date`、`description`、`categories` 和 `tags`，再写 Markdown 正文。提交并推送到 `main` 后，GitHub Actions 会自动重新生成首页、分类、标签、归档及文章页面。
