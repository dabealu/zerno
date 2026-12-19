local autocmd = vim.api.nvim_create_autocmd
local augroup = vim.api.nvim_create_augroup

-- Highlight text briefly after yanking
autocmd("TextYankPost", {
  group = augroup("highlight-yank", { clear = true }),
  callback = function()
    vim.hl.hl_op({ timeout = 200 })
  end,
})

-- Wait for import edits before formatting and writing the buffer.
local function organize_imports(buf)
  local method = "textDocument/codeAction"
  for _, client in ipairs(vim.lsp.get_clients({ bufnr = buf, method = method })) do
    local params = vim.lsp.util.make_range_params(0, client.offset_encoding)
    params.context = { only = { "source.organizeImports" }, diagnostics = {} }
    local response = client:request_sync(method, params, 1000, buf)
    for _, action in ipairs(response and response.result or {}) do
      if action.edit then
        vim.lsp.util.apply_workspace_edit(action.edit, client.offset_encoding)
      end
      if action.command then
        -- Servers may return a Command directly or nested in a CodeAction.
        local command = type(action.command) == "table" and action.command or action
        client:exec_cmd(command, { bufnr = buf })
      end
    end
  end
end

autocmd("BufWritePre", {
  group = augroup("format-on-save", { clear = true }),
  pattern = { "*.go", "*.tf", "*.tfvars" },
  callback = function(args)
    local ft = vim.bo[args.buf].filetype
    if ft == "bigfile" then return end
    if ft == "go" then organize_imports(args.buf) end
    vim.lsp.buf.format({ bufnr = args.buf, async = false, timeout_ms = 3000 })
  end,
})

-- Go: use tabs (gofmt standard)
autocmd("FileType", {
  group = augroup("go-indent", { clear = true }),
  pattern = "go",
  callback = function()
    vim.opt_local.expandtab = false
    vim.opt_local.tabstop = 4
    vim.opt_local.shiftwidth = 4
  end,
})

-- Return to last edit position when opening files
autocmd("BufReadPost", {
  group = augroup("last-position", { clear = true }),
  callback = function()
    local mark = vim.api.nvim_buf_get_mark(0, '"')
    local line_count = vim.api.nvim_buf_line_count(0)
    if mark[1] > 0 and mark[1] <= line_count then
      pcall(vim.api.nvim_win_set_cursor, 0, mark)
    end
  end,
})

-- Auto-session: save/restore open buffers per project directory
-- Sessions are stored in ~/.local/share/nvim/sessions/
-- Decide at startup: :args and session restoration can change the argument list.
if vim.fn.argc() > 0 then return end

local session_dir = vim.fn.stdpath("data") .. "/sessions/"

local function get_session_path()
  local cwd = vim.fn.getcwd()
  local name = cwd:gsub("/", "%%")
  return session_dir .. name .. ".vim"
end

-- Save session on exit (only if real file buffers are open)
autocmd("VimLeavePre", {
  group = augroup("session-save", { clear = true }),
  callback = function()
    -- :restart manages its own session; :restart! deliberately skips it.
    if vim.startswith(vim.v.exitreason, "restart") then return end
    -- Only save if at least one real file buffer exists
    local has_file_buf = false
    for _, buf in ipairs(vim.api.nvim_list_bufs()) do
      if vim.api.nvim_buf_is_loaded(buf)
        and vim.bo[buf].buflisted
        and vim.bo[buf].buftype == ""
        and vim.api.nvim_buf_get_name(buf) ~= "" then
        has_file_buf = true
        break
      end
    end
    if not has_file_buf then return end

    vim.fn.mkdir(session_dir, "p")
    vim.cmd("mksession! " .. vim.fn.fnameescape(get_session_path()))
  end,
})

-- Restore session on start (only when opening nvim with no file arguments)
autocmd("VimEnter", {
  group = augroup("session-restore", { clear = true }),
  nested = true,
  callback = function()
    if vim.v.startreason ~= "normal" then return end
    local session_file = get_session_path()
    if vim.fn.filereadable(session_file) == 1 then
      vim.cmd("silent! source " .. vim.fn.fnameescape(session_file))
    end
  end,
})
