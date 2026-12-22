#import <Cocoa/Cocoa.h>
#import <Security/Security.h>

int ndTerminalKey(const char *account, unsigned char *key, int create) {
    @autoreleasepool {
        NSDictionary *match = @{
            (__bridge id)kSecClass: (__bridge id)kSecClassGenericPassword,
            (__bridge id)kSecAttrService: @"cn.netdesk.toolbox.terminal.v1",
            (__bridge id)kSecAttrAccount: [NSString stringWithUTF8String:account]
        };
        NSMutableDictionary *query = [match mutableCopy];
        query[(__bridge id)kSecReturnData] = @YES;
        CFTypeRef result = NULL;
        OSStatus status = SecItemCopyMatching((__bridge CFDictionaryRef)query, &result);
        if (status == errSecItemNotFound && create) {
            NSMutableDictionary *item = [match mutableCopy];
            item[(__bridge id)kSecValueData] = [NSData dataWithBytes:key length:32];
            item[(__bridge id)kSecAttrLabel] = @"NetDesk 终端密码保护密钥";
            return SecItemAdd((__bridge CFDictionaryRef)item, NULL);
        }
        NSData *data = CFBridgingRelease(result);
        if (status != errSecSuccess || data.length != 32) return -1;
        [data getBytes:key length:32];
        return 0;
    }
}

// Mark the item for password-aware clipboard managers. A later clipboard
// change belongs to the user and must never be cleared by our timer.
int ndCopyLogin(const char *value) {
    @autoreleasepool {
        NSString *text = [NSString stringWithUTF8String:value];
        if (!text) return 0;
        __block BOOL ok = NO;
        dispatch_sync(dispatch_get_main_queue(), ^{
            NSPasteboard *board = [NSPasteboard generalPasteboard];
            NSPasteboardItem *entry = [NSPasteboardItem new];
            [entry setData:NSData.data forType:@"org.nspasteboard.ConcealedType"];
            [entry setData:NSData.data forType:@"org.nspasteboard.TransientType"];
            [entry setString:text forType:NSPasteboardTypeString];
            [board clearContents];
            ok = [board writeObjects:@[entry]];
            NSInteger stamp = board.changeCount;
            if (ok) dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 20*NSEC_PER_SEC),dispatch_get_main_queue(),^{
                if (board.changeCount == stamp) [board clearContents];
            });
        });
        return ok;
    }
}
