// Package mcpserver exposes the query functions as MCP tools over stdio, rendering their results with
// render.
//
// stdout is the protocol channel: nothing else may be written to it; log with log/slog to stderr. Tools hold
// no logic of their own: they resolve arguments, call query, and render. Logic belongs in query, formatting in
// render.
//
// Working here: tool names, descriptions and argument names are an interface the model reads. Changing one
// needs the owner's OK.
package mcpserver
