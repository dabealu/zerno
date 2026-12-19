-- Run via ./hacks/test-nvim.sh
-- Use the repo config and installed plugins in a disposable project.
local config = vim.fn.getcwd() .. "/assets/nvim"
local tmp = vim.fn.tempname()
vim.fn.mkdir(tmp, "p")
vim.fn.chdir(tmp)
vim.env.XDG_STATE_HOME = tmp
vim.env.XDG_CACHE_HOME = tmp .. "/cache"
vim.opt.runtimepath:remove(vim.fn.stdpath("config"))
vim.opt.runtimepath:prepend(config)
vim.uv.fs_copyfile(vim.o.packlockfile, tmp .. "/lock.json")
vim.o.packlockfile = tmp .. "/lock.json"
vim.opt.eventignore:append("VimLeavePre")
vim.cmd.filetype("plugin indent on")
dofile(config .. "/init.lua")
vim.o.undofile = false
vim.o.clipboard = ""
assert(vim.v.errmsg == "", vim.v.errmsg)
print("PASS config load")

local function keys(input)
  vim.api.nvim_feedkeys(vim.keycode(input), "mx", false)
  assert(vim.v.errmsg == "", vim.v.errmsg)
end

vim.fn.writefile({ "module example.org/smoke", "", "go 1.22" }, "go.mod")
vim.fn.writefile({ "package main", 'func main(){fmt.Println("target")}' }, "main.go")
vim.cmd.edit("main.go")
vim.cmd.redraw()
keys("gg0starget<CR>")
assert(vim.fn.expand("<cword>") == "target", "Flash did not jump to target")
print("PASS Flash jump")

assert(vim.wait(10000, function()
  return vim.fn.maparg(" la", "n") ~= ""
end), "Go LSP did not attach")
vim.cmd("silent write")
local saved = table.concat(vim.fn.readfile("main.go"), "\n")
assert(saved:find('import "fmt"', 1, true), "Missing import on save")
assert(saved:find('func main() { fmt.Println("target") }', 1, true), "Go formatting failed")
print("PASS Go imports and formatting")

keys("gg0 la")
assert(vim.wait(5000, function()
  local picker = Snacks.picker.get()[1]
  return picker and picker.list.win:valid() and picker:count() > 0
end), "No code actions")
local picker = Snacks.picker.get()[1]
assert(not picker.preview.win:valid(), "Code actions should not have a file preview")
picker:close()
print("PASS code actions")

vim.fn.writefile({ '{"data":"' .. string.rep("a", 6000000) .. '"}' }, "large.json")
vim.cmd.edit("large.json")
vim.cmd.redraw()
assert(vim.bo.filetype == "bigfile" and not vim.wo.wrap and vim.bo.syntax == "", "Big-file mode failed")
vim.api.nvim_buf_set_lines(0, 1, 1, false, { " " })
keys(" vB")
assert(vim.bo.filetype == "json" and vim.bo.modified and vim.fn.getline(2) == " ", "Lost big-file edit")
print("PASS big-file mode and unsaved edits")
