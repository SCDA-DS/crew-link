Windows resources for CrewLink.exe (icon used for the exe and the tray, version info, manifest).

The compiled result `../rsrc_windows_amd64.syso` is committed so CI builds stay reproducible. To regenerate after
changing anything here (needs `binutils-mingw-w64-x86-64`):

    cd desktop/res && x86_64-w64-mingw32-windres --preprocessor=./nopp.sh -O coff crewlink.rc -o ../rsrc_windows_amd64.syso
