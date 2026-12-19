-- markdown_inline has no filetype mapping, but render-markdown plugin needs it alongside markdown.
if not vim.treesitter.language.add("markdown_inline") then
  require("nvim-treesitter").install({ "markdown_inline" })
end

vim.api.nvim_create_autocmd("FileType", {
  group = vim.api.nvim_create_augroup("treesitter-highlight", { clear = true }),
  callback = function(args)
    if args.match == "bigfile" then return end
    local lang = vim.treesitter.language.get_lang(args.match)
    if not lang then return end
    if vim.treesitter.language.add(lang) then
      vim.treesitter.start(args.buf, lang)
    elseif require("nvim-treesitter.parsers")[lang] then
      require("nvim-treesitter").install({ lang }):await(vim.schedule_wrap(function(err, installed)
        if err or not installed or not vim.api.nvim_buf_is_loaded(args.buf) then return end
        if vim.bo[args.buf].filetype == args.match then vim.treesitter.start(args.buf, lang) end
      end))
    end
  end,
})
