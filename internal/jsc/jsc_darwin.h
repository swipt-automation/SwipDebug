//go:build darwin && cgo

#ifndef JSC_DARWIN_H
#define JSC_DARWIN_H

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>
#include <JavaScriptCore/JavaScript.h>

typedef enum {
	JSC_CREATE,
	JSC_DESTROY,
	JSC_BEGIN,
	JSC_SET_FUNCTION,
	JSC_EVALUATE,
	JSC_TO_STRING,
	JSC_IS_NULL_OR_UNDEFINED,
	JSC_IS_NUMERIC,
} jsc_kind;

typedef enum {
	JSC_RESULT_UNDEFINED,
	JSC_RESULT_BOOL,
	JSC_RESULT_NUMBER,
	JSC_RESULT_STRING,
} jsc_result_kind;

typedef struct {
	void *data;
	size_t length;
	bool wide;
} jsc_text;

typedef struct {
	jsc_kind kind;
	JSValueRef value;
	jsc_text text;
	jsc_text name;
	uintptr_t handle;

	jsc_text out;
	jsc_text exception_name;
	uint64_t run;
	bool flag;
	bool exception;
	bool terminated;
	bool done;
} jsc_command;

typedef struct {
	uintptr_t handle;
	const JSValueRef *arguments;
	size_t count;

	jsc_result_kind result_kind;
	bool flag;
	double number;
	jsc_text text;
	jsc_text error;
	bool done;
} jsc_host_request;

typedef struct jsc_runtime jsc_runtime;

jsc_runtime *jsc_runtime_new(void);
void jsc_runtime_free(jsc_runtime *rt);
void jsc_post(jsc_runtime *rt, jsc_command *cmd);
jsc_host_request *jsc_wait(jsc_runtime *rt, jsc_command *cmd);
void jsc_answer(jsc_runtime *rt, jsc_host_request *request);
void jsc_cancel(jsc_runtime *rt, uint64_t run);

#endif
