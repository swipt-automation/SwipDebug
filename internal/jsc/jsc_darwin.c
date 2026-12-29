//go:build darwin && cgo

#include "jsc_darwin.h"

#include <dlfcn.h>
#include <pthread.h>
#include <stdatomic.h>
#include <stdlib.h>
#include <string.h>

// Private JavaScriptCore API (WebKit 21bb1f66,
// Source/JavaScriptCore/API/JSContextRefPrivate.h:70, 88).
typedef bool (*jsc_should_terminate_callback)(JSContextRef, void *);
typedef void (*jsc_set_time_limit)(JSContextGroupRef, double, jsc_should_terminate_callback, void *);

extern void *objc_autoreleasePoolPush(void);
extern void objc_autoreleasePoolPop(void *pool);

struct jsc_runtime {
	pthread_t thread;
	pthread_mutex_t mutex;
	pthread_cond_t cond;
	jsc_command *pending;
	jsc_host_request *host;
	bool quit;
	JSContextGroupRef group;
	JSGlobalContextRef context;
	jsc_set_time_limit set_limit;
	uint64_t run;
	_Atomic uint64_t cancelled;
	bool terminated;
};

static _Thread_local jsc_runtime *jsc_current;

static const double jsc_check_interval = 0.05;
static const size_t jsc_stack_size = 8 << 20;

static void jsc_service(jsc_runtime *rt, bool *until);

static JSStringRef jsc_take_string(jsc_text *text) {
	JSStringRef string = text->wide
		? JSStringCreateWithCharacters(text->data, text->length)
		: JSStringCreateWithUTF8CString(text->data);
	free(text->data);
	text->data = NULL;
	return string;
}

// The UTF-8 conversion stops at a lone surrogate (WebKit 21bb1f66,
// Source/JavaScriptCore/API/JSStringRef.cpp:89; WebKit 21bb1f66,
// Source/WTF/wtf/unicode/UTF8Conversion.cpp:92).
static jsc_text jsc_text_of(JSStringRef text) {
	size_t length = JSStringGetLength(text);
	size_t capacity = JSStringGetMaximumUTF8CStringSize(text);
	uint8_t *utf8 = malloc(capacity);
	size_t size = JSStringGetUTF8CString(text, (char *)utf8, capacity) - 1;
	size_t units = 0;
	for (size_t index = 0; index < size; index++) {
		units += (utf8[index] & 0xC0) != 0x80;
		units += utf8[index] >= 0xF0;
	}
	jsc_text out = {.data = utf8, .length = size};
	if (units != length) {
		free(utf8);
		JSChar *utf16 = malloc(sizeof(JSChar) * (length > 0 ? length : 1));
		if (length > 0) {
			memcpy(utf16, JSStringGetCharactersPtr(text), sizeof(JSChar) * length);
		}
		out = (jsc_text){.data = utf16, .length = length, .wide = true};
	}
	JSStringRelease(text);
	return out;
}

static jsc_text jsc_string_property(JSContextRef ctx, JSValueRef value, const char *name) {
	if (!JSValueIsObject(ctx, value)) {
		return (jsc_text){0};
	}
	JSStringRef key = JSStringCreateWithUTF8CString(name);
	JSValueRef property = JSObjectGetProperty(ctx, (JSObjectRef)value, key, NULL);
	JSStringRelease(key);
	if (property == NULL || !JSValueIsString(ctx, property)) {
		return (jsc_text){0};
	}
	return jsc_text_of(JSValueToStringCopy(ctx, property, NULL));
}

static void jsc_capture(jsc_runtime *rt, jsc_command *cmd, JSValueRef exception) {
	JSContextRef ctx = rt->context;
	cmd->exception = true;
	cmd->exception_name = jsc_string_property(ctx, exception, "name");
	cmd->out = jsc_string_property(ctx, exception, "message");
	if (cmd->out.data == NULL) {
		JSStringRef text = JSValueToStringCopy(ctx, exception, NULL);
		cmd->out = jsc_text_of(text != NULL ? text : JSStringCreateWithUTF8CString(""));
	}
}

static void jsc_finish(jsc_runtime *rt, jsc_command *cmd, JSValueRef exception) {
	if (rt->terminated) {
		cmd->terminated = true;
	} else if (exception != NULL) {
		jsc_capture(rt, cmd, exception);
	}
}

static JSValueRef jsc_call_host(JSContextRef ctx, JSObjectRef function, JSObjectRef this_object, size_t count, const JSValueRef arguments[], JSValueRef *exception) {
	jsc_runtime *rt = jsc_current;
	jsc_host_request request = {
		.handle = (uintptr_t)JSObjectGetPrivate(function),
		.arguments = arguments,
		.count = count,
	};
	pthread_mutex_lock(&rt->mutex);
	rt->host = &request;
	pthread_cond_broadcast(&rt->cond);
	jsc_service(rt, &request.done);
	pthread_mutex_unlock(&rt->mutex);
	if (rt->terminated) {
		free(request.error.data);
		free(request.text.data);
		return JSValueMakeUndefined(ctx);
	}
	if (request.error.data != NULL) {
		free(request.text.data);
		JSStringRef text = jsc_take_string(&request.error);
		JSValueRef message = JSValueMakeString(ctx, text);
		JSStringRelease(text);
		*exception = JSObjectMakeError(ctx, 1, &message, NULL);
		return JSValueMakeUndefined(ctx);
	}
	switch (request.result_kind) {
	case JSC_RESULT_BOOL:
		return JSValueMakeBoolean(ctx, request.flag);
	case JSC_RESULT_NUMBER:
		return JSValueMakeNumber(ctx, request.number);
	case JSC_RESULT_STRING: {
		JSStringRef text = jsc_take_string(&request.text);
		JSValueRef result = JSValueMakeString(ctx, text);
		JSStringRelease(text);
		return result;
	}
	default:
		return JSValueMakeUndefined(ctx);
	}
}

static JSClassRef jsc_class;
static pthread_once_t jsc_class_once = PTHREAD_ONCE_INIT;

static void jsc_create_class(void) {
	JSClassDefinition definition = kJSClassDefinitionEmpty;
	definition.className = "Function";
	definition.callAsFunction = jsc_call_host;
	jsc_class = JSClassCreate(&definition);
}

static JSObjectRef jsc_make_host(jsc_runtime *rt, uintptr_t handle) {
	pthread_once(&jsc_class_once, jsc_create_class);
	return JSObjectMake(rt->context, jsc_class, (void *)handle);
}

// JavaScriptCore asks this once its thread has spent the limit in CPU time
// since the limit was set or the outermost call entered it, and after an
// answer of false asks again only if the callback set the limit again (WebKit
// 21bb1f66, Source/JavaScriptCore/runtime/Watchdog.cpp:76, 103, 136; WebKit
// 21bb1f66, Source/JavaScriptCore/runtime/VMEntryScopeInlines.h:37).
static bool jsc_should_terminate(JSContextRef ctx, void *context) {
	jsc_runtime *rt = context;
	uint64_t cancelled = atomic_load(&rt->cancelled);
	if (cancelled != 0 && cancelled == rt->run) {
		rt->terminated = true;
		return true;
	}
	if (rt->set_limit != NULL) {
		rt->set_limit(rt->group, jsc_check_interval, jsc_should_terminate, rt);
	}
	return false;
}

// A termination in the microtask checkpoint that runs as the outermost call
// returns leaves its exception pending, and the next call answers it without
// running (WebKit 21bb1f66, Source/JavaScriptCore/runtime/VM.cpp:1495;
// WebKit 21bb1f66, Source/JavaScriptCore/runtime/JSLock.cpp:315, 318).
static void jsc_recover(jsc_runtime *rt) {
	if (!rt->terminated) {
		return;
	}
	JSStringRef empty = JSStringCreateWithCharacters(NULL, 0);
	JSEvaluateScript(rt->context, empty, NULL, NULL, 1, NULL);
	JSStringRelease(empty);
	rt->terminated = false;
}

static void jsc_execute(jsc_runtime *rt, jsc_command *cmd) {
	JSContextRef ctx = rt->context;
	JSValueRef exception = NULL;
	switch (cmd->kind) {
	case JSC_CREATE:
		rt->group = JSContextGroupCreate();
		rt->context = JSGlobalContextCreateInGroup(rt->group, NULL);
		rt->set_limit = (jsc_set_time_limit)dlsym(RTLD_DEFAULT, "JSContextGroupSetExecutionTimeLimit");
		if (rt->set_limit != NULL) {
			rt->set_limit(rt->group, jsc_check_interval, jsc_should_terminate, rt);
		}
		break;
	case JSC_DESTROY:
		JSGlobalContextRelease(rt->context);
		JSContextGroupRelease(rt->group);
		rt->quit = true;
		break;
	case JSC_BEGIN:
		cmd->run = ++rt->run;
		jsc_recover(rt);
		break;
	case JSC_SET_FUNCTION: {
		JSStringRef name = jsc_take_string(&cmd->name);
		JSObjectSetProperty(ctx, JSContextGetGlobalObject(ctx), name, jsc_make_host(rt, cmd->handle), kJSPropertyAttributeNone, NULL);
		JSStringRelease(name);
		break;
	}
	case JSC_EVALUATE: {
		JSStringRef script = jsc_take_string(&cmd->text);
		JSStringRef url = jsc_take_string(&cmd->name);
		JSEvaluateScript(ctx, script, NULL, url, 1, &exception);
		JSStringRelease(script);
		JSStringRelease(url);
		jsc_finish(rt, cmd, exception);
		break;
	}
	case JSC_TO_STRING: {
		JSStringRef text = JSValueToStringCopy(ctx, cmd->value, &exception);
		if (text != NULL) {
			cmd->out = jsc_text_of(text);
		}
		jsc_finish(rt, cmd, exception);
		break;
	}
	case JSC_IS_NULL_OR_UNDEFINED:
		cmd->flag = JSValueIsNull(ctx, cmd->value) || JSValueIsUndefined(ctx, cmd->value);
		break;
	case JSC_IS_NUMERIC:
		cmd->flag = !JSValueIsUndefined(ctx, cmd->value) &&
			!JSValueIsNull(ctx, cmd->value) &&
			!JSValueIsBoolean(ctx, cmd->value) &&
			!JSValueIsString(ctx, cmd->value) &&
			!JSValueIsSymbol(ctx, cmd->value) &&
			!JSValueIsObject(ctx, cmd->value);
		break;
	}
}

static void jsc_service(jsc_runtime *rt, bool *until) {
	while (!*until) {
		jsc_command *cmd = rt->pending;
		if (cmd == NULL) {
			pthread_cond_wait(&rt->cond, &rt->mutex);
			continue;
		}
		rt->pending = NULL;
		pthread_mutex_unlock(&rt->mutex);
		void *pool = objc_autoreleasePoolPush();
		jsc_execute(rt, cmd);
		objc_autoreleasePoolPop(pool);
		pthread_mutex_lock(&rt->mutex);
		cmd->done = true;
		pthread_cond_broadcast(&rt->cond);
	}
}

static void *jsc_thread_main(void *argument) {
	jsc_runtime *rt = argument;
	jsc_current = rt;
	pthread_mutex_lock(&rt->mutex);
	jsc_service(rt, &rt->quit);
	pthread_mutex_unlock(&rt->mutex);
	return NULL;
}

jsc_runtime *jsc_runtime_new(void) {
	jsc_runtime *rt = calloc(1, sizeof(jsc_runtime));
	pthread_mutex_init(&rt->mutex, NULL);
	pthread_cond_init(&rt->cond, NULL);
	pthread_attr_t attributes;
	pthread_attr_init(&attributes);
	pthread_attr_setstacksize(&attributes, jsc_stack_size);
	pthread_create(&rt->thread, &attributes, jsc_thread_main, rt);
	pthread_attr_destroy(&attributes);
	return rt;
}

void jsc_runtime_free(jsc_runtime *rt) {
	pthread_join(rt->thread, NULL);
	pthread_mutex_destroy(&rt->mutex);
	pthread_cond_destroy(&rt->cond);
	free(rt);
}

void jsc_post(jsc_runtime *rt, jsc_command *cmd) {
	pthread_mutex_lock(&rt->mutex);
	rt->pending = cmd;
	pthread_cond_broadcast(&rt->cond);
	pthread_mutex_unlock(&rt->mutex);
}

jsc_host_request *jsc_wait(jsc_runtime *rt, jsc_command *cmd) {
	pthread_mutex_lock(&rt->mutex);
	while (rt->host == NULL && !cmd->done) {
		pthread_cond_wait(&rt->cond, &rt->mutex);
	}
	jsc_host_request *request = rt->host;
	rt->host = NULL;
	pthread_mutex_unlock(&rt->mutex);
	return request;
}

void jsc_cancel(jsc_runtime *rt, uint64_t run) {
	atomic_store(&rt->cancelled, run);
}

void jsc_answer(jsc_runtime *rt, jsc_host_request *request) {
	pthread_mutex_lock(&rt->mutex);
	request->done = true;
	pthread_cond_broadcast(&rt->cond);
	pthread_mutex_unlock(&rt->mutex);
}
