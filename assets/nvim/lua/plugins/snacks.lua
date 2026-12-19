require("snacks").setup({
  picker = {
    enabled = true,
    -- A named preset lets vim.ui.select keep its compact, preview-free layout.
    layout = { preset = "zerno" },
    layouts = {
      zerno = {
        fullscreen = true,
        layout = {
          box = "vertical",
          {
            box = "vertical",
            border = "single",
            title = "{title} {live} {flags}",
            { win = "input", height = 1, border = "bottom" },
            { win = "list", border = "none" },
          },
          { win = "preview", title = "{preview}", border = "single", height = 0.6 },
        },
      },
    },
    win = {
      list = {
        wo = {
          wrap = true,
          linebreak = true,
          breakindent = true,
        },
      },
      preview = {
        wo = {
          wrap = true,
          linebreak = true,
          breakindent = true,
          showbreak = "",
        },
      },
    },
    sources = {
      projects = { dev = { "~/src", "~/dev", "~/projects" } },
      files = { hidden = true },
      grep = { hidden = true },
      lines = { layout = { preset = "zerno" } },
      explorer = {
        layout = { preset = "zerno" },
        jump = { close = true }, -- Close explorer when opening files (directories stay open)
      },
      lsp_symbols = {
        filter = {
          default = {
            "Class",
            "Constructor",
            "Enum",
            "Field",
            "Function",
            "Interface",
            "Method",
            "Module",
            "Namespace",
            "Package",
            "Property",
            "Struct",
            "Trait",
            "Variable",
            "Constant",
          },
        },
      },
    },
  },
  explorer = {
    enabled = true,
  },
  notifier = {
    enabled = true,
    timeout = 10000,
  },
  input = {
    enabled = true,
  },
  indent = {
    enabled = false,
  },
  scope = {
    enabled = true,
  },
  words = {
    enabled = true,
  },
  bigfile = {
    enabled = true,
    size = 5 * 1024 * 1024,
    line_length = 5000, -- average line length catches smaller minified files
    setup = function(ctx)
      -- Snacks normally restores regex syntax, which can hit E363 on long lines.
      vim.b[ctx.buf].bigfile_ft = ctx.ft
      vim.b[ctx.buf].completion = false
      vim.bo[ctx.buf].syntax = ""
      Snacks.util.wo(0, { foldmethod = "manual", statuscolumn = "", wrap = false, cursorline = false })
    end,
  },
  statuscolumn = {
    enabled = true,
  },
  gitbrowse = {
    enabled = true,
  },
  zen = {
    enabled = true,
  },
})

local map = vim.keymap.set

-- Find group
map("n", "<leader>f.", function() Snacks.picker.resume() end, { desc = "Resume last picker" })
map("n", "<leader>ff", function() Snacks.picker.files() end, { desc = "Find files" })
map("n", "<leader>fg", function() Snacks.picker.grep() end, { desc = "Grep across project" })
map("n", "<leader>fT", function()
  Snacks.picker.grep({ title = "TODOs", search = [[\b(TODO|FIXME|HACK|NOTE|BUG|WARN):]], live = false })
end, { desc = "Find TODOs" })
map("n", "<leader>fw", function() Snacks.picker.grep_word() end, { desc = "Grep word under cursor" })
map("n", "<leader>fb", function() Snacks.picker.buffers() end, { desc = "Find buffer" })
map("n", "<leader>fr", function() Snacks.picker.recent() end, { desc = "Recent files" })
map("n", "<leader>f/", function() Snacks.picker.lines() end, { desc = "Search in current buffer" })
map("n", "<leader>fh", function() Snacks.picker.help() end, { desc = "Help tags" })
map("n", "<leader>fk", function() Snacks.picker.keymaps() end, { desc = "Find keybindings" })
map("n", "<leader>fu", function() Snacks.picker.undo() end, { desc = "Undo history" })
map("n", "<leader>fq", function() Snacks.picker.qflist() end, { desc = "Search quickfix list" })
map("n", "<leader>fG", function() Snacks.picker.git_status() end, { desc = "Git status (changed files)" })
map("n", "<leader>fL", function() Snacks.picker.git_log() end, { desc = "Git log (commits)" })

-- File explorer (fullscreen, closes on file open, stays open for directories)
map("n", "<leader>e", function() Snacks.picker.explorer() end, { desc = "Toggle file explorer" })

-- Words navigation (LSP references)
map("n", "]w", function() Snacks.words.jump(vim.v.count1) end, { desc = "Next LSP reference" })
map("n", "[w", function() Snacks.words.jump(-vim.v.count1) end, { desc = "Prev LSP reference" })

-- Git: open in browser
map("n", "<leader>gB", function() Snacks.gitbrowse() end, { desc = "Open in browser" })

-- Project picker (scans ~/src/ for repos)
map("n", "<leader>p", function() Snacks.picker.projects() end, { desc = "Open project" })

-- LSP pickers (defined here because they use Snacks.picker)
map("n", "<leader>ls", function() Snacks.picker.lsp_symbols() end, { desc = "Document symbols" })
map("n", "<leader>lw", function() Snacks.picker.lsp_workspace_symbols() end, { desc = "Workspace symbols" })
map("n", "<leader>ld", function() Snacks.picker.diagnostics() end, { desc = "Diagnostics" })
map("n", "<leader>lb", function() Snacks.picker.diagnostics_buffer() end, { desc = "Buffer diagnostics" })
map("n", "<leader>ll", function()
  Snacks.picker.pick({
    title = "LSP locations",
    multi = {
      "lsp_definitions",
      { source = "lsp_references", include_declaration = false },
      "lsp_implementations",
      "lsp_type_definitions",
      "lsp_declarations",
      "lsp_incoming_calls",
      "lsp_outgoing_calls",
    },
    jump = { tagstack = true, reuse_win = true },
  })
end, { desc = "LSP locations and calls" })
map("n", "<leader>lt", function()
  vim.ui.input({ prompt = "Set filetype: " }, function(input)
    if input and input ~= "" then vim.bo.filetype = input end
  end)
end, { desc = "Set filetype" })
