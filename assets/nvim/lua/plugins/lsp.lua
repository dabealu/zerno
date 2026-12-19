-- Go templates: register as gotmpl filetype (gopls already handles this filetype)
vim.filetype.add({ extension = { gotmpl = "gotmpl" } })

-- blink.cmp: autocompletion
require("blink.cmp").setup({
  keymap = {
    preset = "super-tab",
    ["<S-Tab>"] = { "select_prev", "snippet_backward", "fallback" },
  },
  appearance = {
    nerd_font_variant = "mono",
  },
  completion = {
    menu = {
      auto_show = true,
      auto_show_delay_ms = 100,
    },
    list = {
      max_items = 8,
      selection = {
        preselect = true,
        auto_insert = false,
      },
    },
    documentation = {
      auto_show = false,
    },
    accept = { auto_brackets = { enabled = true } },
    ghost_text = { enabled = false },
  },
  sources = {
    default = { "lsp", "buffer" },
    min_keyword_length = 2,
    providers = {
      buffer = {
        min_keyword_length = 3,
        opts = {
          get_bufnrs = function()
            return { vim.api.nvim_get_current_buf() }
          end,
        },
      },
    },
  },
  fuzzy = {
    max_typos = 0,
    use_proximity = false,
    frecency = { enabled = false },
    sorts = { "exact", "score", "sort_text" },
  },
  signature = { enabled = true },
})

-- Only override servers that need settings beyond nvim-lspconfig's defaults.
vim.lsp.config("gopls", {
  settings = {
    gopls = {
      hints = { parameterNames = true },
      analyses = {
        unusedparams = true,
        shadow = true,
      },
      staticcheck = true,
      experimentalPostfixCompletions = false,
    },
  },
})

vim.lsp.config("lua_ls", {
  settings = {
    Lua = {
      runtime = {
        version = "LuaJIT",
      },
      diagnostics = {
        globals = { "vim", "Snacks" },
      },
      workspace = {
        library = vim.api.nvim_get_runtime_file("", true),
        checkThirdParty = false,
      },
      telemetry = {
        enable = false,
      },
    },
  },
})

vim.lsp.config("yamlls", {
  settings = {
    yaml = {
      schemas = {
        ["https://json.schemastore.org/github-workflow.json"] = "/.github/workflows/*",
        ["https://json.schemastore.org/kustomization.json"] = "kustomization.yaml",
      },
      validate = true,
    },
  },
})

-- Mason: auto-install and auto-enable LSP servers
require("mason").setup()
require("mason-lspconfig").setup({
  ensure_installed = {
    "gopls",
    "lua_ls",
    "yamlls",
    "bashls",
    "jsonls",
    "terraformls",
    "pyright",
    "taplo",
    "marksman",
  },
  automatic_enable = true,
})

-- LSP keymaps (set when an LSP client attaches to a buffer)
vim.api.nvim_create_autocmd("LspAttach", {
  group = vim.api.nvim_create_augroup("lsp-keymaps", { clear = true }),
  callback = function(event)
    local map = function(keys, func, desc)
      vim.keymap.set("n", keys, func, { buffer = event.buf, desc = desc })
    end

    -- Navigation (no leader, high frequency), mirrors keys in gr*
    map("gd", vim.lsp.buf.definition, "Go to definition")
    map("gD", vim.lsp.buf.declaration, "Go to declaration")
    map("K", vim.lsp.buf.hover, "Hover documentation")

    -- LSP actions (leader group)
    map("<leader>ln", vim.lsp.buf.rename, "Rename symbol")
    map("<leader>la", vim.lsp.buf.code_action, "Code action")
    map("<leader>le", vim.diagnostic.open_float, "Show error details")
    map("<leader>lf", function() vim.lsp.buf.format({ async = false }) end, "Format buffer")

    local client = vim.lsp.get_client_by_id(event.data.client_id)
    if client and client:supports_method("textDocument/inlayHint", event.buf) then
      map("<leader>tH", function()
        local hints = vim.lsp.inlay_hint
        local filter = { bufnr = event.buf }
        hints.enable(not hints.is_enabled(filter), filter)
      end, "Toggle inlay hints")
    end
  end,
})
