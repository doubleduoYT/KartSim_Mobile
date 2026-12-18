#include <jni.h>
#include <stdlib.h>
#include <string.h>

extern int KartSimOpen(char *);
extern char *KartSimDispatch(char *, int);
extern void KartSimFree(char *);
extern void KartSimClose(void);

JNIEXPORT jboolean JNICALL
Java_mobile_kartsim_game_EmbeddedBackend_open(JNIEnv *env, jclass cls, jbyteArray path) {
    if (!path) return JNI_FALSE;
    jsize size = (*env)->GetArrayLength(env, path);
    if (size < 1 || size > 4096) return JNI_FALSE;
    char* directory = malloc((size_t)size + 1);
    if (!directory) return JNI_FALSE;
    (*env)->GetByteArrayRegion(env, path, 0, size, (jbyte*)directory);
    directory[size] = '\0';
    jboolean opened = JNI_FALSE;
    if (!(*env)->ExceptionCheck(env) && !memchr(directory, 0, (size_t)size)) {
        opened = KartSimOpen(directory) ? JNI_TRUE : JNI_FALSE;
    }
    free(directory);
    return opened;
}

JNIEXPORT jbyteArray JNICALL
Java_mobile_kartsim_game_EmbeddedBackend_dispatch(JNIEnv *env, jclass cls, jbyteArray input) {
    if (!input) return NULL;
    jsize size = (*env)->GetArrayLength(env, input);
    if (size < 1 || size > (2 << 20)) return NULL;
    char* buffer = malloc((size_t)size);
    if (!buffer) return NULL;
    (*env)->GetByteArrayRegion(env, input, 0, size, (jbyte*)buffer);
    char* output = NULL;
    if (!(*env)->ExceptionCheck(env)) output = KartSimDispatch(buffer, size);
    free(buffer);
    if (!output) return NULL;
    size_t length = strlen(output);
    jbyteArray reply = (*env)->NewByteArray(env, (jsize)length);
    if (reply) (*env)->SetByteArrayRegion(env, reply, 0, (jsize)length, (jbyte*)output);
    KartSimFree(output);
    return reply;
}

JNIEXPORT void JNICALL
Java_mobile_kartsim_game_EmbeddedBackend_close(JNIEnv *env, jclass cls) {
    KartSimClose();
}
