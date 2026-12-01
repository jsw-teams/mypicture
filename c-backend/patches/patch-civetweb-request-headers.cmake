if(NOT DEFINED SOURCE_DIR)
  message(FATAL_ERROR "CivetWeb source directory was not provided")
endif()

set(source_file "${SOURCE_DIR}/src/civetweb.c")
file(READ "${source_file}" source)
string(ASCII 9 tab)

set(old_transfer "${tab}if (h_chunk != NULL)\n${tab}    && mg_strcasecmp(cl, \"identity\")) {\n${tab}${tab}if ((0!=mg_strcasecmp(cl, \"chunked\")) || (h_len!=NULL)) {")
set(new_transfer "${tab}if ((h_chunk != NULL) && mg_strcasecmp(h_chunk, \"identity\")) {\n${tab}${tab}if ((0 != mg_strcasecmp(h_chunk, \"chunked\")) || (h_len != NULL)) {")
string(FIND "${source}" "${old_transfer}" transfer_position)
if(transfer_position GREATER_EQUAL 0)
  string(REPLACE "${old_transfer}" "${new_transfer}" source "${source}")
else()
  string(FIND "${source}" "${new_transfer}" patched_transfer_position)
  if(patched_transfer_position LESS 0)
    message(FATAL_ERROR "CivetWeb request-header code changed; review the local parser patch")
  endif()
endif()

set(old_length "${tab}${tab}/* Request has content length set */\n${tab}${tab}char *endptr = NULL;\n${tab}${tab}conn->content_len = strtoll(cl, &endptr, 10);\n${tab}${tab}if ((endptr == cl) || (conn->content_len < 0)) {")
set(new_length "${tab}${tab}/* Request has content length set */\n${tab}${tab}char *endptr = NULL;\n${tab}${tab}conn->content_len = strtoll(h_len, &endptr, 10);\n${tab}${tab}if ((endptr == h_len) || (conn->content_len < 0)) {")
string(FIND "${source}" "${old_length}" length_position)
if(length_position GREATER_EQUAL 0)
  string(REPLACE "${old_length}" "${new_length}" source "${source}")
else()
  string(FIND "${source}" "${new_length}" patched_length_position)
  if(patched_length_position LESS 0)
    message(FATAL_ERROR "CivetWeb Content-Length parser changed; review the local parser patch")
  endif()
endif()

file(WRITE "${source_file}" "${source}")

set(form_file "${SOURCE_DIR}/src/handle_form.inl")
file(READ "${form_file}" form_source)
set(old_form_marker [=[static int
url_encoded_field_found(]=])
set(new_form_marker [=[static int
multipart_filename_hex(unsigned char value)
{
	if (value >= (unsigned char)'0' && value <= (unsigned char)'9') return (int)(value - (unsigned char)'0');
	value = (unsigned char)tolower(value);
	if (value >= (unsigned char)'a' && value <= (unsigned char)'f') return (int)(value - (unsigned char)'a') + 10;
	return -1;
}

static int
multipart_filename_decode(const char *src, int src_len, char *dst, int dst_len, int is_form_url_encoded)
{
	int i, out = 0;
	(void)is_form_url_encoded;
	if (src == NULL || dst == NULL || src_len < 0 || dst_len <= 0) return -1;
	for (i = 0; i < src_len; ++i) {
		unsigned char value = (unsigned char)src[i];
		if (value == (unsigned char)'%' && i + 2 < src_len) {
			int high = multipart_filename_hex((unsigned char)src[i + 1]);
			int low = multipart_filename_hex((unsigned char)src[i + 2]);
			if (high >= 0 && low >= 0) {
				value = (unsigned char)((high << 4) | low);
				i += 2;
			}
		}
		if (value == 0 || value < 0x20 || value == 0x7f || out >= dst_len - 1) return -1;
		dst[out++] = (char)value;
	}
	dst[out] = '\0';
	return out;
}

static int
url_encoded_field_found(]=])
string(FIND "${form_source}" "${old_form_marker}" form_marker_position)
if(form_marker_position GREATER_EQUAL 0)
  string(REPLACE "${old_form_marker}" "${new_form_marker}" form_source "${form_source}")
else()
  string(FIND "${form_source}" "${new_form_marker}" patched_form_marker_position)
  if(patched_form_marker_position LESS 0)
    message(FATAL_ERROR "CivetWeb multipart filename decoder changed; review the local parser patch")
  endif()
endif()

set(old_filename_decoder "mg_url_decode(filename,")
set(new_filename_decoder "multipart_filename_decode(filename,")
string(FIND "${form_source}" "${old_filename_decoder}" filename_decoder_position)
if(filename_decoder_position GREATER_EQUAL 0)
  string(REPLACE "${old_filename_decoder}" "${new_filename_decoder}" form_source "${form_source}")
else()
  string(FIND "${form_source}" "${new_filename_decoder}" patched_filename_decoder_position)
  if(patched_filename_decoder_position LESS 0)
    message(FATAL_ERROR "CivetWeb multipart filename call changed; review the local parser patch")
  endif()
endif()

file(WRITE "${form_file}" "${form_source}")
