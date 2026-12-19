local map = vim.keymap.set

-- Reflection commands
map("n", "<leader>vm", "<cmd>messages<CR>", { desc = "Show messages" })
map("n", "<leader>vh", "<cmd>checkhealth<CR>", { desc = "Health check" })
map("n", "<leader>vM", "<cmd>Mason<CR>", { desc = "Mason LSP manager" })
map("n", "<leader>vs", "<cmd>scriptnames<CR>", { desc = "Script names" })
map("n", "<leader>vr", function() Snacks.picker.registers() end, { desc = "Registers" })
map("n", "<leader>vc", function() Snacks.picker.command_history() end, { desc = "Command history" })
map("n", "<leader>vv", "<cmd>version<CR>", { desc = "Version info" })

map("n", "<leader>vn", function() Snacks.picker.notifications() end, { desc = "Notification history" })

-- Restore normal FileType handling in place, including any unsaved edits.
map("n", "<leader>vB", function()
  if vim.bo.filetype ~= "bigfile" then return end
  for _, win in ipairs(vim.fn.win_findbuf(vim.api.nvim_get_current_buf())) do
    vim.fn.win_execute(win, "setlocal foldmethod< statuscolumn< wrap< cursorline<")
  end
  vim.b.completion = nil
  vim.bo.filetype = vim.b.bigfile_ft or ""
  vim.b.bigfile_ft = nil
  require("gitsigns").attach()
end, { desc = "Disable bigfile mode" })

-- Open vim cheatsheet
map("n", "<leader>v?", function()
  local path = vim.fn.expand("~/src/zerno/vim-cheatsheet.md")
  if vim.fn.filereadable(path) == 1 then
    vim.cmd("edit " .. path)
  else
    vim.notify("vim-cheatsheet.md not found at " .. path, vim.log.levels.WARN)
  end
end, { desc = "Open vim cheatsheet" })
