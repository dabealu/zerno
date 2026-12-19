require("gitsigns").setup({
  on_attach = function(bufnr)
    if vim.bo[bufnr].filetype == "bigfile" then return false end
    local gs = require("gitsigns")
    local map = function(keys, func, desc)
      vim.keymap.set("n", keys, func, { buffer = bufnr, desc = desc })
    end

    map({ "]h", "<leader>gn" }, function() gs.nav_hunk("next") end, "Next git hunk")
    map({ "[h", "<leader>gN" }, function() gs.nav_hunk("prev") end, "Previous git hunk")
    map("<leader>gs", gs.stage_hunk, "Stage hunk")
    map("<leader>gu", gs.undo_stage_hunk, "Undo stage hunk")
    map("<leader>gr", gs.reset_hunk, "Reset hunk")
    map("<leader>gp", gs.preview_hunk, "Preview hunk")
    map("<leader>gb", gs.blame_line, "Blame line")
    map("<leader>gd", gs.diffthis, "Diff this file")
  end,
})
