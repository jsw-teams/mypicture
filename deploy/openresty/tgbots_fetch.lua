local cjson = require "cjson.safe"

local function json_error(status, msg)
    ngx.status = status
    ngx.header["Content-Type"] = "application/json; charset=utf-8"
    ngx.header["Cache-Control"] = "no-store"
    ngx.say(cjson.encode({ ok = false, error_code = status, description = msg }))
    return ngx.exit(status)
end

local args = ngx.req.get_uri_args()
local bot_token = tostring(args.bot_token or "")
local file_id = tostring(args.file_id or "")
if bot_token == "" or file_id == "" then
    return json_error(400, "missing bot_token or file_id")
end

local getfile_uri = "/__tgbots_proxy/bot" .. bot_token .. "/getFile"
local getfile_res = ngx.location.capture(getfile_uri, { method = ngx.HTTP_GET, args = { file_id = file_id } })
if not getfile_res then
    return json_error(502, "getFile upstream unavailable")
end
if getfile_res.status >= 400 then
    ngx.status = getfile_res.status
    ngx.header["Content-Type"] = getfile_res.header["Content-Type"] or "application/json; charset=utf-8"
    ngx.header["Cache-Control"] = "no-store"
    if getfile_res.body and getfile_res.body ~= "" then
        ngx.print(getfile_res.body)
    end
    return ngx.exit(getfile_res.status)
end

local payload, err = cjson.decode(getfile_res.body)
if not payload or payload.ok ~= true or type(payload.result) ~= "table" then
    return json_error(502, "invalid getFile response")
end

local file_path = tostring(payload.result.file_path or "")
if file_path == "" then
    return json_error(502, "empty file_path")
end

local function ext_ct(path)
    local lower = string.lower(path)
    if lower:match("%.jpe?g$") then return "image/jpeg" end
    if lower:match("%.png$") then return "image/png" end
    if lower:match("%.gif$") then return "image/gif" end
    if lower:match("%.webp$") then return "image/webp" end
    if lower:match("%.svg$") then return "image/svg+xml" end
    if lower:match("%.mp4$") then return "video/mp4" end
    if lower:match("%.mov$") then return "video/quicktime" end
    if lower:match("%.webm$") then return "video/webm" end
    if lower:match("%.m4v$") then return "video/x-m4v" end
    return "application/octet-stream"
end

local function stream_local_file(abs_path)
    local allowed_prefixes = {
        "/var/lib/telegram-bot-api/",
        "/srv/telegram-bot-api/",
        "/opt/telegram-bot-api/",
    }
    local ok = false
    for _, prefix in ipairs(allowed_prefixes) do
        if abs_path:sub(1, #prefix) == prefix then
            ok = true
            break
        end
    end
    if not ok then
        return json_error(403, "file_path outside allowed roots")
    end

    local f = io.open(abs_path, "rb")
    if not f then
        return json_error(404, "local file not found")
    end
    local size = f:seek("end")
    f:seek("set", 0)

    ngx.status = 200
    ngx.header["Content-Type"] = ext_ct(abs_path)
    ngx.header["Content-Length"] = size
    ngx.header["Cache-Control"] = "private, max-age=0, no-store, no-cache, must-revalidate"
    ngx.header["X-Accel-Buffering"] = "no"

    while true do
        local chunk = f:read(65536)
        if not chunk then break end
        ngx.print(chunk)
        local ok_flush, flush_err = ngx.flush(true)
        if not ok_flush then
            f:close()
            return ngx.exit(499)
        end
    end
    f:close()
    return ngx.exit(200)
end

if file_path:sub(1, 1) == "/" then
    return stream_local_file(file_path)
end

local normalized = file_path:gsub("^%./", "")
local file_uri = "/__tgbots_proxy/file/bot" .. bot_token .. "/" .. normalized
local file_res = ngx.location.capture(file_uri, { method = ngx.HTTP_GET })
if not file_res then
    return json_error(502, "file upstream unavailable")
end
if file_res.status >= 400 then
    ngx.status = file_res.status
    ngx.header["Content-Type"] = file_res.header["Content-Type"] or "application/json; charset=utf-8"
    ngx.header["Cache-Control"] = "no-store"
    if file_res.body and file_res.body ~= "" then
        ngx.print(file_res.body)
    end
    return ngx.exit(file_res.status)
end

ngx.status = 200
if file_res.header["Content-Type"] then
    ngx.header["Content-Type"] = file_res.header["Content-Type"]
else
    ngx.header["Content-Type"] = ext_ct(normalized)
end
if file_res.header["Content-Length"] then
    ngx.header["Content-Length"] = file_res.header["Content-Length"]
end
ngx.header["Cache-Control"] = "private, max-age=0, no-store, no-cache, must-revalidate"
ngx.print(file_res.body)
return ngx.exit(200)
